package mysql

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
	mysqldriver "github.com/go-sql-driver/mysql"
)

func TestMySQLPluginIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_MYSQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MYSQL_INTEGRATION=1 to run against MySQL or MariaDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cfg := integrationConfig(ctx, t)
	cfg["read_only"] = false
	cfg["require_destructive_confirmation"] = true
	cfg["row_limit"] = 50
	cfg["query_timeout"] = "10s"

	sess, err := connect(ctx, plugin.ConnectConfig{
		Config: cfg,
		Net:    plugintest.DirectTransport(),
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)

	createdDatabase := "shellcn_it_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err := createDatabase(rowMutationRC(ctx, s, nil, map[string]any{"name": createdDatabase, "if_not_exists": true})); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = s.db.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+quoteIdent(createdDatabase))
	})
	databases, err := listDatabases(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, nil, nil))
	if err != nil {
		t.Fatalf("list databases after create: %v", err)
	}
	if !pageHasName(databases.(plugin.Page[plugin.TableRow]), createdDatabase) {
		t.Fatalf("created database was not listed: %#v", databases)
	}

	// View drop round-trip: create a view, drop it through the handler, verify gone.
	if _, err := s.db.ExecContext(ctx, "CREATE VIEW "+qualified(createdDatabase, "shellcn_v")+" AS SELECT 1 AS x"); err != nil {
		t.Fatalf("seed view: %v", err)
	}
	if _, err := dropView(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"database": createdDatabase, "view": "shellcn_v"}, nil, nil)); err != nil {
		t.Fatalf("drop view: %v", err)
	}
	var vcount int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.VIEWS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?", createdDatabase, "shellcn_v").Scan(&vcount); err != nil || vcount != 0 {
		t.Fatalf("expected view dropped, got %d err=%v", vcount, err)
	}

	seedStatements := []string{
		`
CREATE TABLE IF NOT EXISTS shellcn_people (
  id bigint unsigned auto_increment PRIMARY KEY,
  name varchar(255) NOT NULL,
  access_token varchar(255) NOT NULL
);`,
		`TRUNCATE TABLE shellcn_people`,
		`INSERT INTO shellcn_people (name, access_token) VALUES ('alice', 'secret-token')`,
	}
	for _, statement := range seedStatements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed database: %v", err)
		}
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = s.db.ExecContext(cleanupCtx, `DROP TABLE IF EXISTS shellcn_people`)
	})

	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1", Username: "admin"}, s, nil, nil, nil)
	list, err := listTables(rc)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	if !pageHasName(list.(plugin.Page[plugin.TableRow]), "shellcn_people") {
		t.Fatalf("created table was not listed: %#v", list)
	}

	rows, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"database": cfg["database"].(string), "table": "shellcn_people"}, nil, nil))
	if err != nil {
		t.Fatalf("table rows: %v", err)
	}
	page := rows.(plugin.Page[plugin.TableRow])
	if len(page.Items) != 1 || page.Items[0]["access_token"] != plugin.RedactedValue {
		t.Fatalf("expected redacted table data, got %#v", page.Items)
	}

	// Free-text search filters the data grid server-side (per-column).
	people := map[string]string{"database": cfg["database"].(string), "table": "shellcn_people"}
	matched, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, people, url.Values{"filter": {"alice"}}, nil))
	if err != nil {
		t.Fatalf("filtered rows: %v", err)
	}
	if len(matched.(plugin.Page[plugin.TableRow]).Items) != 1 {
		t.Fatalf("filter 'alice' should match 1 row, got %#v", matched.(plugin.Page[plugin.TableRow]).Items)
	}
	missed, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, people, url.Values{"filter": {"zzz-nomatch"}}, nil))
	if err != nil {
		t.Fatalf("filtered rows (miss): %v", err)
	}
	if len(missed.(plugin.Page[plugin.TableRow]).Items) != 0 {
		t.Fatalf("filter 'zzz-nomatch' should match 0 rows, got %#v", missed.(plugin.Page[plugin.TableRow]).Items)
	}

	result := runEditorQuery(ctx, t, s, `SELECT name, access_token FROM shellcn_people`)
	if len(result["rows"].([]any)) != 1 || result["rows"].([]any)[0].([]any)[1] != plugin.RedactedValue {
		t.Fatalf("expected redacted query result, got %#v", result["rows"])
	}

	// Editable data grid: rows carry _key from the primary key.
	if key, ok := page.Items[0][plugin.RowKey].(map[string]any); !ok || key["id"] == nil {
		t.Fatalf("table rows must carry a _key from the primary key: %#v", page.Items[0])
	}

	database := cfg["database"].(string)
	params := map[string]string{"database": database, "table": "shellcn_people"}
	if _, err := insertRow(rowMutationRC(ctx, s, params, map[string]any{"values": map[string]any{"name": "bob", "access_token": "tok"}})); err != nil {
		t.Fatalf("insert row: %v", err)
	}
	var bobID int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM shellcn_people WHERE name = 'bob'`).Scan(&bobID); err != nil {
		t.Fatalf("read inserted row: %v", err)
	}
	if _, err := updateRow(rowMutationRC(ctx, s, params, map[string]any{"key": map[string]any{"id": bobID}, "values": map[string]any{"name": "bob2"}})); err != nil {
		t.Fatalf("update row: %v", err)
	}
	var name string
	if err := s.db.QueryRowContext(ctx, `SELECT name FROM shellcn_people WHERE id = ?`, bobID).Scan(&name); err != nil || name != "bob2" {
		t.Fatalf("expected updated name bob2, got %q err=%v", name, err)
	}
	if _, err := deleteRow(rowMutationRC(ctx, s, params, map[string]any{"key": map[string]any{"id": bobID}})); err != nil {
		t.Fatalf("delete row: %v", err)
	}
	var remaining int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM shellcn_people`).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("expected 1 row after delete, got %d err=%v", remaining, err)
	}
	if _, err := updateRow(rowMutationRC(ctx, s, params, map[string]any{"key": map[string]any{"name": "alice"}, "values": map[string]any{"access_token": "x"}})); err == nil {
		t.Fatal("update with a non-primary-key key must be rejected")
	}

	// Hierarchical tree: databases are expandable branches, drilling into tables.
	dbTree, err := treeDatabases(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, nil, nil))
	if err != nil {
		t.Fatalf("tree databases: %v", err)
	}
	var branch *plugin.TreeNode
	for i, n := range dbTree.(plugin.Page[plugin.TreeNode]).Items {
		if n.Label == database {
			branch = &dbTree.(plugin.Page[plugin.TreeNode]).Items[i]
		}
	}
	if branch == nil || branch.ChildrenSource == nil || branch.Leaf {
		t.Fatalf("database node must be an expandable branch: %#v", branch)
	}
	relTree, err := treeRelations(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, url.Values{"p.database": {database}}, nil))
	if err != nil {
		t.Fatalf("tree relations: %v", err)
	}
	found := false
	for _, n := range relTree.(plugin.Page[plugin.TreeNode]).Items {
		if n.Label == "shellcn_people" && n.Leaf {
			found = true
		}
	}
	if !found {
		t.Fatalf("table leaf not found under database branch: %#v", relTree)
	}

	// Column/index management via declarative DDL actions.
	if _, err := createIndex(rowMutationRC(ctx, s, params, map[string]any{"name": "ix_people_name", "columns": "name", "unique": false})); err != nil {
		t.Fatalf("create index: %v", err)
	}
	var idx int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema = ? AND table_name = 'shellcn_people' AND index_name = 'ix_people_name'`, database).Scan(&idx); err != nil || idx == 0 {
		t.Fatalf("expected created index, got %d err=%v", idx, err)
	}
	if _, err := dropIndex(rowMutationRC(ctx, s, map[string]string{"database": database, "table": "shellcn_people", "name": "ix_people_name"}, nil)); err != nil {
		t.Fatalf("drop index: %v", err)
	}
	if _, err := dropColumn(rowMutationRC(ctx, s, map[string]string{"database": database, "table": "shellcn_people", "name": "access_token"}, nil)); err != nil {
		t.Fatalf("drop column: %v", err)
	}
	var cols int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = ? AND table_name = 'shellcn_people' AND column_name = 'access_token'`, database).Scan(&cols); err != nil || cols != 0 {
		t.Fatalf("expected access_token column dropped, got %d err=%v", cols, err)
	}

	// Structural DDL round-trips on a dedicated table: constraint add/drop,
	// rename, and column alter.
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE shellcn_ddl (id bigint unsigned AUTO_INCREMENT PRIMARY KEY, email varchar(255) NOT NULL, price int NOT NULL DEFAULT 0)`); err != nil {
		t.Fatalf("seed ddl table: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = s.db.ExecContext(cleanupCtx, `DROP TABLE IF EXISTS shellcn_ddl_renamed`)
		_, _ = s.db.ExecContext(cleanupCtx, `DROP TABLE IF EXISTS shellcn_ddl`)
	})
	ddlParams := map[string]string{"database": database, "table": "shellcn_ddl"}

	// Constraint add (UNIQUE) then drop (DROP INDEX), verified via TABLE_CONSTRAINTS.
	if _, err := addConstraint(rowMutationRC(ctx, s, ddlParams, map[string]any{"kind": "UNIQUE", "name": "uq_email", "columns": "email"})); err != nil {
		t.Fatalf("add unique constraint: %v", err)
	}
	if !constraintExists(ctx, t, s, database, "shellcn_ddl", "uq_email") {
		t.Fatal("expected uq_email constraint to exist after add")
	}
	if _, err := dropConstraint(rowMutationRC(ctx, s, map[string]string{"database": database, "table": "shellcn_ddl", "name": "uq_email", "type": "UNIQUE"}, nil)); err != nil {
		t.Fatalf("drop unique constraint: %v", err)
	}
	if constraintExists(ctx, t, s, database, "shellcn_ddl", "uq_email") {
		t.Fatal("expected uq_email constraint to be gone after drop")
	}

	// Column alter (MODIFY then CHANGE rename), verified via information_schema.
	if _, err := alterColumn(rowMutationRC(ctx, s, map[string]string{"database": database, "table": "shellcn_ddl", "name": "email"}, map[string]any{"type": "varchar(128)", "nullable": true})); err != nil {
		t.Fatalf("modify column: %v", err)
	}
	var nullable, colType string
	if err := s.db.QueryRowContext(ctx, `SELECT IS_NULLABLE, COLUMN_TYPE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = 'shellcn_ddl' AND COLUMN_NAME = 'email'`, database).Scan(&nullable, &colType); err != nil {
		t.Fatalf("read altered column: %v", err)
	}
	if nullable != "YES" || !strings.Contains(strings.ToLower(colType), "varchar(128)") {
		t.Fatalf("expected nullable varchar(128), got nullable=%q type=%q", nullable, colType)
	}
	if _, err := alterColumn(rowMutationRC(ctx, s, map[string]string{"database": database, "table": "shellcn_ddl", "name": "email"}, map[string]any{"new_name": "contact_email", "type": "varchar(128)", "nullable": true})); err != nil {
		t.Fatalf("rename column: %v", err)
	}
	var renamed int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = 'shellcn_ddl' AND COLUMN_NAME = 'contact_email'`, database).Scan(&renamed); err != nil || renamed != 1 {
		t.Fatalf("expected column renamed to contact_email, got %d err=%v", renamed, err)
	}

	// Table rename, verified by listing.
	if _, err := renameTable(rowMutationRC(ctx, s, ddlParams, map[string]any{"name": "shellcn_ddl_renamed"})); err != nil {
		t.Fatalf("rename table: %v", err)
	}
	var oldExists, newExists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = 'shellcn_ddl'`, database).Scan(&oldExists); err != nil {
		t.Fatalf("read old table: %v", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = 'shellcn_ddl_renamed'`, database).Scan(&newExists); err != nil {
		t.Fatalf("read renamed table: %v", err)
	}
	if oldExists != 0 || newExists != 1 {
		t.Fatalf("expected table renamed (old=%d new=%d)", oldExists, newExists)
	}

	// Database drop round-trip on a throwaway database.
	dropDB := "shellcn_drop_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err := s.db.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(dropDB)); err != nil {
		t.Fatalf("seed database to drop: %v", err)
	}
	if _, err := dropDatabase(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"database": dropDB}, nil, nil)); err != nil {
		t.Fatalf("drop database: %v", err)
	}
	var dbExists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?`, dropDB).Scan(&dbExists); err != nil || dbExists != 0 {
		t.Fatalf("expected database dropped, got %d err=%v", dbExists, err)
	}

	// User management round-trip: create → grant → verify → drop → verify gone.
	itUser := "shellcn_it_user_" + strconv.FormatInt(time.Now().UnixNano()%100000, 10)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = s.db.ExecContext(cleanupCtx, "DROP USER IF EXISTS "+quoteDefault(itUser)+"@"+quoteDefault("%"))
	})
	if _, err := createUser(rowMutationRC(ctx, s, nil, map[string]any{"username": itUser, "host": "%", "password": "Sh3llcn!pw"})); err != nil {
		t.Fatalf("create user: %v", err)
	}
	userParams := map[string]string{"user": itUser, "host": "%"}
	users, err := listUsers(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, nil, nil))
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	foundUser := false
	for _, u := range users.(plugin.Page[plugin.TableRow]).Items {
		if u["user"] == itUser {
			foundUser = true
		}
	}
	if !foundUser {
		t.Fatalf("created user was not listed: %s", itUser)
	}

	if _, err := grantUser(rowMutationRC(ctx, s, userParams, map[string]any{"privileges": []any{"SELECT", "INSERT"}, "scope": database + ".*"})); err != nil {
		t.Fatalf("grant user: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "ALTER USER "+quoteDefault(itUser)+"@"+quoteDefault("%")+" PASSWORD EXPIRE ACCOUNT LOCK"); err != nil {
		t.Fatalf("lock user: %v", err)
	}
	overview, err := userOverview(plugin.NewRequestContext(ctx, plugin.User{}, s, userParams, nil, nil))
	if err != nil {
		t.Fatalf("user overview: %v", err)
	}
	status := overview.(plugin.TableRow)
	for _, key := range []string{"locked", "password_expired"} {
		if got := fmt.Sprint(status[key]); got != "1" && got != "true" {
			t.Fatalf("%s = %#v for a locked user with an expired password", key, status[key])
		}
	}
	grants, err := s.db.QueryContext(ctx, "SHOW GRANTS FOR "+quoteDefault(itUser)+"@"+quoteDefault("%"))
	if err != nil {
		t.Fatalf("show grants: %v", err)
	}
	grantedSelect := false
	for grants.Next() {
		var line string
		if err := grants.Scan(&line); err != nil {
			t.Fatalf("scan grant: %v", err)
		}
		if strings.Contains(line, "SELECT") && strings.Contains(line, quoteIdent(database)) {
			grantedSelect = true
		}
	}
	_ = grants.Close()
	if !grantedSelect {
		t.Fatalf("expected SELECT grant on %s for user", database)
	}

	if _, err := dropUser(plugin.NewRequestContext(ctx, plugin.User{}, s, userParams, nil, nil)); err != nil {
		t.Fatalf("drop user: %v", err)
	}
	var userCount int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM mysql.user WHERE User = ? AND Host = ?", itUser, "%").Scan(&userCount); err != nil || userCount != 0 {
		t.Fatalf("expected user dropped, got %d err=%v", userCount, err)
	}

	// Foreign-key cells carry generic _links to the referenced table.
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE shellcn_orders (id bigint unsigned AUTO_INCREMENT PRIMARY KEY, person_id bigint unsigned, FOREIGN KEY (person_id) REFERENCES shellcn_people(id))`); err != nil {
		t.Fatalf("create child table: %v", err)
	}
	t.Cleanup(func() {
		_, _ = s.db.ExecContext(context.Background(), `DROP TABLE IF EXISTS shellcn_orders`)
	})
	if _, err := s.db.ExecContext(ctx, `INSERT INTO shellcn_orders (person_id) VALUES (1)`); err != nil {
		t.Fatalf("seed child row: %v", err)
	}
	orderRows, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"database": database, "table": "shellcn_orders"}, nil, nil))
	if err != nil {
		t.Fatalf("child table rows: %v", err)
	}
	if links, ok := orderRows.(plugin.Page[plugin.TableRow]).Items[0][plugin.RowLinks].(map[string]plugin.ResourceIdentity); !ok || links["person_id"].Name != "shellcn_people" {
		t.Fatalf("expected _links[person_id] -> shellcn_people, got %#v", orderRows.(plugin.Page[plugin.TableRow]).Items[0][plugin.RowLinks])
	}

	// MySQL reports COLUMN_KEY=PRI for a UNIQUE NOT NULL column when a table has
	// no primary key; the graph must not call it one.
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE shellcn_nopk (code varchar(20) NOT NULL UNIQUE, note text)`); err != nil {
		t.Fatalf("create table without primary key: %v", err)
	}
	t.Cleanup(func() {
		_, _ = s.db.ExecContext(context.Background(), `DROP TABLE IF EXISTS shellcn_nopk`)
	})

	// Foreign-key relationship graph (ERD) over the FK created above.
	graph, err := relationGraph(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, url.Values{"p.database": {database}}, nil))
	if err != nil {
		t.Fatalf("relation graph: %v", err)
	}
	if !hasEdge(graph.(sqldb.GraphPayload), database+".shellcn_orders", database+".shellcn_people") {
		t.Fatalf("expected FK edge orders -> people, got %#v", graph)
	}
	if key := graphFieldKey(graph.(sqldb.GraphPayload), database+".shellcn_people", "id"); key != "pk" {
		t.Fatalf("people.id key = %q, want pk", key)
	}
	if key := graphFieldKey(graph.(sqldb.GraphPayload), database+".shellcn_nopk", "code"); key != "" {
		t.Fatalf("nopk.code key = %q, want none", key)
	}
}

func TestMySQLBoundedRowPagingIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_MYSQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MYSQL_INTEGRATION=1 to run against MySQL or MariaDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	cfg := integrationConfig(ctx, t)
	cfg["read_only"] = false
	cfg["row_limit"] = 500
	cfg["query_timeout"] = "30s"

	sess, err := connect(ctx, plugin.ConnectConfig{Config: cfg, Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)

	const (
		seeded    = 240
		pageLimit = 25
	)
	database := cfg["database"].(string)
	table := "shellcn_paging"

	if _, err := s.db.ExecContext(ctx, "DROP TABLE IF EXISTS "+qualified(database, table)); err != nil {
		t.Fatalf("drop seed table: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "CREATE TABLE "+qualified(database, table)+" (id bigint unsigned PRIMARY KEY, label varchar(64) NOT NULL)"); err != nil {
		t.Fatalf("create seed table: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = s.db.ExecContext(cleanupCtx, "DROP TABLE IF EXISTS "+qualified(database, table))
	})
	var values []string
	var args []any
	for i := 1; i <= seeded; i++ {
		values = append(values, "(?, ?)")
		args = append(args, i, "row-"+strconv.Itoa(i))
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO "+qualified(database, table)+" (id, label) VALUES "+strings.Join(values, ","), args...); err != nil {
		t.Fatalf("seed rows: %v", err)
	}

	params := map[string]string{"database": database, "table": table}
	pageAt := func(cursor string, extra url.Values) plugin.Page[plugin.TableRow] {
		t.Helper()
		q := url.Values{"limit": {strconv.Itoa(pageLimit)}, "sort": {"id"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		for k, v := range extra {
			q[k] = v
		}
		out, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, params, q, nil))
		if err != nil {
			t.Fatalf("table rows (cursor %q): %v", cursor, err)
		}
		return out.(plugin.Page[plugin.TableRow])
	}

	first := pageAt("", nil)
	if len(first.Items) != pageLimit {
		t.Fatalf("first page must be bounded to %d rows, got %d", pageLimit, len(first.Items))
	}
	if first.NextCursor == "" {
		t.Fatal("first page of a multi-page table must carry a NextCursor")
	}
	if first.Total != nil {
		t.Fatalf("Total must be omitted by default (no COUNT(*) per page), got %d", *first.Total)
	}

	seen := map[int64]int{}
	cursor := ""
	pages := 0
	for {
		page := pageAt(cursor, nil)
		pages++
		if pages > seeded {
			t.Fatal("paging did not terminate")
		}
		if len(page.Items) > pageLimit {
			t.Fatalf("page %d exceeded the limit: %d rows", pages, len(page.Items))
		}
		if page.NextCursor != "" && len(page.Items) != pageLimit {
			t.Fatalf("page %d is short (%d rows) but claims a next page", pages, len(page.Items))
		}
		if page.NextCursor != "" && page.Total != nil {
			t.Fatalf("Total must stay omitted while paging, got %d on page %d", *page.Total, pages)
		}
		for _, row := range page.Items {
			id, ok := rowID(row["id"])
			if !ok {
				t.Fatalf("unexpected id value %#v", row["id"])
			}
			seen[id]++
			if seen[id] > 1 {
				t.Fatalf("row id %d returned on more than one page", id)
			}
		}
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			t.Fatalf("cursor did not advance past %q", cursor)
		}
		cursor = page.NextCursor
	}
	if want := (seeded + pageLimit - 1) / pageLimit; pages != want {
		t.Fatalf("expected %d bounded pages, walked %d", want, pages)
	}
	if len(seen) != seeded {
		t.Fatalf("paging covered %d distinct rows, want %d", len(seen), seeded)
	}
	for i := int64(1); i <= seeded; i++ {
		if seen[i] != 1 {
			t.Fatalf("row id %d was seen %d times across pages", i, seen[i])
		}
	}

	// The exact count stays available, but only when the caller opts in.
	counted := pageAt("", url.Values{"filter." + sqldb.CountFilterKey: {sqldb.CountExact}})
	if counted.Total == nil || *counted.Total != seeded {
		t.Fatalf("filter.%s=%s must return the exact total %d, got %v", sqldb.CountFilterKey, sqldb.CountExact, seeded, counted.Total)
	}
	if len(counted.Items) != pageLimit || counted.NextCursor == "" {
		t.Fatalf("an exact count must not widen the page: %d rows, cursor %q", len(counted.Items), counted.NextCursor)
	}

	// A collection that fits in one page reports a free, exact total.
	whole, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, params, url.Values{"limit": {"500"}, "sort": {"id"}}, nil))
	if err != nil {
		t.Fatalf("single page: %v", err)
	}
	single := whole.(plugin.Page[plugin.TableRow])
	if single.NextCursor != "" || single.Total == nil || *single.Total != seeded {
		t.Fatalf("a fully contained collection must report an exact total: cursor %q total %v", single.NextCursor, single.Total)
	}
}

func rowID(value any) (int64, bool) {
	switch v := value.(type) {
	case int64:
		return v, true
	case uint64:
		return int64(v), true
	case float64:
		return int64(v), true
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		return n, err == nil
	case []byte:
		n, err := strconv.ParseInt(string(v), 10, 64)
		return n, err == nil
	}
	return 0, false
}

func rowMutationRC(ctx context.Context, s *Session, params map[string]string, body map[string]any) *plugin.RequestContext {
	raw, _ := json.Marshal(body)
	return plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, params, nil, raw)
}

func integrationConfig(ctx context.Context, t *testing.T) map[string]any {
	t.Helper()
	if raw := os.Getenv("SHELLCN_MYSQL_DSN"); raw != "" {
		return configFromDSN(t, raw)
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker CLI unavailable and SHELLCN_MYSQL_DSN is not set")
	}
	name := "shellcn-mysql-it-" + time.Now().UTC().Format("20060102150405")
	run(ctx, t, "docker", "run", "-d", "--rm", "--name", name,
		"-e", "MYSQL_ROOT_PASSWORD=shellcn",
		"-e", "MYSQL_DATABASE=shellcn",
		"-p", "127.0.0.1::3306",
		"mysql:8.4")
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_ = exec.CommandContext(cleanupCtx, "docker", "rm", "-f", name).Run()
	})
	out := run(ctx, t, "docker", "port", name, "3306/tcp")
	host, portText, err := net.SplitHostPort(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("unexpected docker port output: %q", out)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("parse docker port %q: %v", portText, err)
	}
	cfg := map[string]any{
		"host":      host,
		"port":      port,
		"database":  "shellcn",
		"username":  "root",
		"password":  "shellcn",
		"tls_mode":  "disable",
		"read_only": false,
	}
	deadline := time.Now().Add(45 * time.Second)
	for {
		sess, err := connect(ctx, plugin.ConnectConfig{
			Config: cfg,
			Net:    plugintest.DirectTransport(),
		})
		if err == nil {
			_ = sess.Close()
			return cfg
		}
		if time.Now().After(deadline) {
			t.Fatalf("mysql container did not become ready: %v", err)
		}
		time.Sleep(750 * time.Millisecond)
	}
}

func configFromDSN(t *testing.T, raw string) map[string]any {
	t.Helper()
	if !strings.Contains(raw, "://") {
		cfg, err := mysqldriver.ParseDSN(raw)
		if err != nil {
			t.Fatalf("parse SHELLCN_MYSQL_DSN: %v", err)
		}
		host, portText, err := net.SplitHostPort(cfg.Addr)
		if err != nil {
			t.Fatalf("parse DSN address %q: %v", cfg.Addr, err)
		}
		port, err := strconv.Atoi(portText)
		if err != nil {
			t.Fatalf("parse DSN port: %v", err)
		}
		return map[string]any{
			"host":      host,
			"port":      port,
			"database":  cfg.DBName,
			"username":  cfg.User,
			"password":  cfg.Passwd,
			"tls_mode":  cmp.Or(cfg.TLSConfig, "disable"),
			"read_only": false,
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse SHELLCN_MYSQL_DSN: %v", err)
	}
	port := defaultPort
	if u.Port() != "" {
		if port, err = strconv.Atoi(u.Port()); err != nil {
			t.Fatalf("parse DSN port: %v", err)
		}
	}
	password, _ := u.User.Password()
	return map[string]any{
		"host":      u.Hostname(),
		"port":      port,
		"database":  strings.TrimPrefix(u.Path, "/"),
		"username":  u.User.Username(),
		"password":  password,
		"tls_mode":  cmp.Or(u.Query().Get("tls"), "disable"),
		"read_only": false,
	}
}

func run(ctx context.Context, t *testing.T, name string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out)
}

func pageHasName(page plugin.Page[plugin.TableRow], name string) bool {
	for _, item := range page.Items {
		if item["name"] == name {
			return true
		}
	}
	return false
}

func constraintExists(ctx context.Context, t *testing.T, s *Session, database, table, name string) bool {
	t.Helper()
	var count int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = ? AND TABLE_NAME = ? AND CONSTRAINT_NAME = ?`,
		database, table, name).Scan(&count); err != nil {
		t.Fatalf("read constraint %q: %v", name, err)
	}
	return count > 0
}

func hasEdge(g sqldb.GraphPayload, source, target string) bool {
	for _, e := range g.Edges {
		if e.Source == source && e.Target == target {
			return true
		}
	}
	return false
}

func graphFieldKey(g sqldb.GraphPayload, node, field string) string {
	for _, n := range g.Nodes {
		if n.ID != node {
			continue
		}
		for _, f := range n.Fields {
			if f.Name == field {
				return f.Key
			}
		}
	}
	return "<missing>"
}
