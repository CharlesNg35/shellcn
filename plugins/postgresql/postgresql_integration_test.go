package postgresql

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestPostgreSQLPluginIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
	pool, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}

	if _, err := pool.Exec(ctx, `
CREATE TABLE IF NOT EXISTS public.shellcn_people (
  id bigserial PRIMARY KEY,
  name text NOT NULL,
  password text NOT NULL
);
TRUNCATE public.shellcn_people;
INSERT INTO public.shellcn_people (name, password) VALUES ('alice', 'secret-password')`); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, `DROP TABLE IF EXISTS public.shellcn_people`)
	})

	// A shared slot database holds many more tables than one page, so the list
	// is searched by name rather than read from the first page.
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1", Username: "admin"}, s, nil, url.Values{"filter": {"shellcn_"}}, nil)
	list, err := listTables(rc)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	if !pageHasName(list.(plugin.Page[plugin.TableRow]), "shellcn_people") {
		t.Fatalf("created table was not listed: %#v", list)
	}

	// Database-level create: the schema is chosen in the form (body), not the path.
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = pool.Exec(cctx, `DROP TABLE IF EXISTS public.shellcn_dbcreate`)
	})
	if _, err := createTable(rowMutationRC(ctx, s, nil, map[string]any{
		"schema": "public", "name": "shellcn_dbcreate",
		"columns": []map[string]any{{"name": "id", "type": "bigint", "primary": true}},
	})); err != nil {
		t.Fatalf("database-level create table: %v", err)
	}
	dbList, err := listTables(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"schema": "public"}, nil, nil))
	if err != nil {
		t.Fatalf("list tables after database-level create: %v", err)
	}
	if !pageHasName(dbList.(plugin.Page[plugin.TableRow]), "shellcn_dbcreate") {
		t.Fatalf("database-level created table was not listed: %#v", dbList)
	}

	rows, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"schema": "public", "table": "shellcn_people"}, nil, nil))
	if err != nil {
		t.Fatalf("table rows: %v", err)
	}
	page := rows.(plugin.Page[plugin.TableRow])
	if len(page.Items) != 1 || page.Items[0]["password"] != plugin.RedactedValue {
		t.Fatalf("expected redacted table data, got %#v", page.Items)
	}

	result := runEditorQuery(ctx, t, s, "", `SELECT name, password FROM public.shellcn_people`)
	if len(result["rows"].([]any)) != 1 || result["rows"].([]any)[0].([]any)[1] != plugin.RedactedValue {
		t.Fatalf("expected redacted query result, got %#v", result["rows"])
	}

	// Editable data grid: rows carry _key from the primary key.
	if key, ok := page.Items[0][plugin.RowKey].(map[string]any); !ok || key["id"] == nil {
		t.Fatalf("table rows must carry a _key from the primary key: %#v", page.Items[0])
	}

	// Insert → update → delete a row through the grid's mutation routes.
	tableParams := map[string]string{"schema": "public", "table": "shellcn_people"}
	if _, err := insertRow(rowMutationRC(ctx, s, tableParams, map[string]any{"values": map[string]any{"name": "bob", "password": "pw"}})); err != nil {
		t.Fatalf("insert row: %v", err)
	}
	var bobID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM public.shellcn_people WHERE name = 'bob'`).Scan(&bobID); err != nil {
		t.Fatalf("read inserted row: %v", err)
	}
	if _, err := updateRow(rowMutationRC(ctx, s, tableParams, map[string]any{"key": map[string]any{"id": bobID}, "values": map[string]any{"name": "bob2"}})); err != nil {
		t.Fatalf("update row: %v", err)
	}
	var name string
	if err := pool.QueryRow(ctx, `SELECT name FROM public.shellcn_people WHERE id = $1`, bobID).Scan(&name); err != nil || name != "bob2" {
		t.Fatalf("expected updated name bob2, got %q err=%v", name, err)
	}
	if _, err := deleteRow(rowMutationRC(ctx, s, tableParams, map[string]any{"key": map[string]any{"id": bobID}})); err != nil {
		t.Fatalf("delete row: %v", err)
	}
	var remaining int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM public.shellcn_people`).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("expected 1 row after delete, got %d err=%v", remaining, err)
	}

	// A non-primary-key key must be refused server-side (no mass update).
	if _, err := updateRow(rowMutationRC(ctx, s, tableParams, map[string]any{"key": map[string]any{"name": "alice"}, "values": map[string]any{"password": "x"}})); err == nil {
		t.Fatal("update with a non-primary-key key must be rejected")
	}

	// A foreign-key column's cells carry _links to the referenced table.
	if _, err := pool.Exec(ctx, `CREATE TABLE public.shellcn_orders (id bigserial PRIMARY KEY, person_id bigint REFERENCES public.shellcn_people(id))`); err != nil {
		t.Fatalf("create child table: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.shellcn_orders (person_id) VALUES (1)`); err != nil {
		t.Fatalf("seed child row: %v", err)
	}
	orderRows, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"schema": "public", "table": "shellcn_orders"}, nil, nil))
	if err != nil {
		t.Fatalf("child table rows: %v", err)
	}
	links, ok := orderRows.(plugin.Page[plugin.TableRow]).Items[0][plugin.RowLinks].(map[string]plugin.ResourceIdentity)
	if !ok || links["person_id"].Name != "shellcn_people" {
		t.Fatalf("expected _links[person_id] -> shellcn_people, got %#v", orderRows.(plugin.Page[plugin.TableRow]).Items[0][plugin.RowLinks])
	}

	graph, err := relationGraph(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, url.Values{"p.schema": {"public"}}, nil))
	if err != nil {
		t.Fatalf("relation graph: %v", err)
	}
	payload := graph.(sqldb.GraphPayload)
	if !hasEdge(payload, "public.shellcn_orders", "public.shellcn_people") {
		t.Fatalf("expected FK edge orders -> people, got %#v", payload)
	}
	if key := graphFieldKey(payload, "public.shellcn_people", "id"); key != "pk" {
		t.Fatalf("people.id key = %q, want pk", key)
	}

	assertColumnPrivilegesLimitTheGraph(ctx, t, cfg, pool)

	// Cover the table structure + catalog routes the UI drives.
	structRoutes := map[string]func(*plugin.RequestContext) (any, error){
		"columns": tableColumnsRoute, "indexes": tableIndexes,
		"constraints": tableConstraints, "ddl": tableDDL,
	}
	for label, fn := range structRoutes {
		if _, err := fn(plugin.NewRequestContext(ctx, plugin.User{}, s, tableParams, nil, nil)); err != nil {
			t.Fatalf("%s route: %v", label, err)
		}
	}
	catalogRoutes := map[string]func(*plugin.RequestContext) (any, error){
		"databases": listDatabases, "schemas": listSchemas, "views": listViews,
		"functions": listFunctions, "sequences": listSequences, "completion": completionRoute,
	}
	for label, fn := range catalogRoutes {
		if _, err := fn(rc); err != nil {
			t.Fatalf("%s route: %v", label, err)
		}
	}

	// Column/index management via declarative DDL actions.
	if _, err := createIndex(rowMutationRC(ctx, s, tableParams, map[string]any{"name": "ix_people_name", "columns": "name", "unique": false})); err != nil {
		t.Fatalf("create index: %v", err)
	}
	var idx int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM pg_indexes WHERE schemaname='public' AND tablename='shellcn_people' AND indexname='ix_people_name'`).Scan(&idx); err != nil || idx != 1 {
		t.Fatalf("expected created index, got %d err=%v", idx, err)
	}
	if _, err := dropIndex(rowMutationRC(ctx, s, map[string]string{"schema": "public", "table": "shellcn_people", "name": "ix_people_name"}, nil)); err != nil {
		t.Fatalf("drop index: %v", err)
	}
	if _, err := dropColumn(rowMutationRC(ctx, s, map[string]string{"schema": "public", "table": "shellcn_people", "name": "password"}, nil)); err != nil {
		t.Fatalf("drop column: %v", err)
	}
	var cols int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='shellcn_people' AND column_name='password'`).Scan(&cols); err != nil || cols != 0 {
		t.Fatalf("expected password column dropped, got %d err=%v", cols, err)
	}

	// Constraint add → drop round-trip (a UNIQUE on name).
	if _, err := addConstraint(rowMutationRC(ctx, s, tableParams, map[string]any{"name": "uq_people_name", "type": constraintUnique, "columns": []any{"name"}})); err != nil {
		t.Fatalf("add constraint: %v", err)
	}
	var con int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM pg_constraint WHERE conname='uq_people_name' AND conrelid='public.shellcn_people'::regclass`).Scan(&con); err != nil || con != 1 {
		t.Fatalf("expected created constraint, got %d err=%v", con, err)
	}
	if _, err := dropConstraint(rowMutationRC(ctx, s, map[string]string{"schema": "public", "table": "shellcn_people", "name": "uq_people_name"}, nil)); err != nil {
		t.Fatalf("drop constraint: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM pg_constraint WHERE conname='uq_people_name' AND conrelid='public.shellcn_people'::regclass`).Scan(&con); err != nil || con != 0 {
		t.Fatalf("expected dropped constraint, got %d err=%v", con, err)
	}

	// Rename a column, then change its type; verify both via the columns route.
	if _, err := renameColumn(rowMutationRC(ctx, s, map[string]string{"schema": "public", "table": "shellcn_people", "name": "name"}, map[string]any{"newName": "full_name"})); err != nil {
		t.Fatalf("rename column: %v", err)
	}
	if _, err := alterColumn(rowMutationRC(ctx, s, map[string]string{"schema": "public", "table": "shellcn_people", "name": "full_name"}, map[string]any{"type": "varchar(120)", "using": "full_name::varchar(120)"})); err != nil {
		t.Fatalf("alter column: %v", err)
	}
	cres, err := tableColumnsRoute(plugin.NewRequestContext(ctx, plugin.User{}, s, tableParams, nil, nil))
	if err != nil {
		t.Fatalf("columns route after alter: %v", err)
	}
	if !pageHasName(cres.(plugin.Page[plugin.TableRow]), "full_name") {
		t.Fatalf("renamed column full_name not listed: %#v", cres)
	}
	var dtype string
	if err := pool.QueryRow(ctx, `SELECT data_type FROM information_schema.columns WHERE table_schema='public' AND table_name='shellcn_people' AND column_name='full_name'`).Scan(&dtype); err != nil || dtype != "character varying" {
		t.Fatalf("expected character varying after alter, got %q err=%v", dtype, err)
	}

	// Rename the table, verify via the tables list, then rename it back so the
	// remaining assertions (and cleanup) still find shellcn_people.
	if _, err := renameTable(rowMutationRC(ctx, s, tableParams, map[string]any{"newName": "shellcn_persons"})); err != nil {
		t.Fatalf("rename table: %v", err)
	}
	renamed, err := listTables(rc)
	if err != nil {
		t.Fatalf("list tables after rename: %v", err)
	}
	if !pageHasName(renamed.(plugin.Page[plugin.TableRow]), "shellcn_persons") {
		t.Fatalf("renamed table shellcn_persons not listed: %#v", renamed)
	}
	if _, err := renameTable(rowMutationRC(ctx, s, map[string]string{"schema": "public", "table": "shellcn_persons"}, map[string]any{"newName": "shellcn_people"})); err != nil {
		t.Fatalf("rename table back: %v", err)
	}

	// View create → drop round-trip.
	if _, err := pool.Exec(ctx, `CREATE VIEW public.shellcn_people_v AS SELECT id, full_name FROM public.shellcn_people`); err != nil {
		t.Fatalf("seed view: %v", err)
	}
	if _, err := dropView(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"schema": "public", "view": "shellcn_people_v"}, nil, nil)); err != nil {
		t.Fatalf("drop view: %v", err)
	}
	var vcount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM pg_views WHERE schemaname='public' AND viewname='shellcn_people_v'`).Scan(&vcount); err != nil || vcount != 0 {
		t.Fatalf("expected view dropped, got %d err=%v", vcount, err)
	}

	// DROP DATABASE must succeed even after the connection has browsed (and
	// cached a pool to) the target database.
	if _, err := createDatabase(rowMutationRC(ctx, s, nil, map[string]any{"name": "shellcn_droptest"})); err != nil {
		t.Fatalf("create database: %v", err)
	}
	if _, err := listSchemas(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, url.Values{"p.database": {"shellcn_droptest"}}, nil)); err != nil {
		t.Fatalf("browse new database: %v", err)
	}
	if _, err := dropDatabase(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"database": "shellcn_droptest"}, nil, nil)); err != nil {
		t.Fatalf("drop database after browsing: %v", err)
	}
}

// TestPostgreSQLBoundedTableRowsIntegration pins the bounded-loading contract of
// tableRows: a big table is served one LIMIT+1 page at a time with a working
// offset cursor and no COUNT(*) per page, while a small table still reports an
// exact total and an exact count stays available on request.
func TestPostgreSQLBoundedTableRowsIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	cfg := integrationConfig(ctx, t)
	cfg["row_limit"] = 500
	cfg["query_timeout"] = "10s"

	sess, err := connect(ctx, plugin.ConnectConfig{Config: cfg, Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)
	pool, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}

	const seeded = 250
	const limit = 25
	if _, err := pool.Exec(ctx, `
DROP TABLE IF EXISTS public.shellcn_paging;
DROP TABLE IF EXISTS public.shellcn_paging_small;
CREATE TABLE public.shellcn_paging (id bigint PRIMARY KEY, label text NOT NULL);
INSERT INTO public.shellcn_paging (id, label)
  SELECT g, 'row-' || g FROM generate_series(1, `+strconv.Itoa(seeded)+`) AS g;
CREATE TABLE public.shellcn_paging_small (id bigint PRIMARY KEY, label text NOT NULL);
INSERT INTO public.shellcn_paging_small (id, label)
  SELECT g, 'small-' || g FROM generate_series(1, 3) AS g`); err != nil {
		t.Fatalf("seed paging tables: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, `DROP TABLE IF EXISTS public.shellcn_paging; DROP TABLE IF EXISTS public.shellcn_paging_small`)
	})
	var seedCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM public.shellcn_paging`).Scan(&seedCount); err != nil {
		t.Fatalf("verify seed: %v", err)
	}
	if seedCount != seeded {
		t.Fatalf("seed is incomplete: want %d rows, got %d", seeded, seedCount)
	}

	bigParams := map[string]string{"schema": "public", "table": "shellcn_paging"}
	fetch := func(table, cursor string) plugin.Page[plugin.TableRow] {
		t.Helper()
		q := url.Values{"limit": {strconv.Itoa(limit)}, "sort": {"id"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		res, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s,
			map[string]string{"schema": "public", "table": table}, q, nil))
		if err != nil {
			t.Fatalf("table rows (%s cursor=%q): %v", table, cursor, err)
		}
		return res.(plugin.Page[plugin.TableRow])
	}

	// One bounded page: the handler returns exactly `limit` rows out of 250, and
	// hands back a cursor instead of loading the rest.
	first := fetch("shellcn_paging", "")
	if len(first.Items) != limit {
		t.Fatalf("expected exactly one bounded page of %d rows, got %d", limit, len(first.Items))
	}
	if first.NextCursor == "" {
		t.Fatal("expected a non-empty NextCursor while more rows remain")
	}
	// The fix: no COUNT(*) per page, so the total is omitted unless asked for.
	if first.Total != nil {
		t.Fatalf("expected Total to be omitted for a multi-page table, got %d", *first.Total)
	}

	// Walk the cursor to exhaustion: pages must be distinct, contiguous and cover
	// every seeded row, and paging must terminate with an empty cursor.
	seen := map[int64]int{}
	var order []int64
	cursor, pages := first.NextCursor, 1
	collect := func(page plugin.Page[plugin.TableRow]) {
		t.Helper()
		for _, item := range page.Items {
			id, ok := item["id"].(int64)
			if !ok {
				t.Fatalf("expected int64 id, got %#v", item["id"])
			}
			seen[id]++
			order = append(order, id)
		}
	}
	collect(first)
	for cursor != "" {
		if pages > seeded {
			t.Fatal("paging did not terminate")
		}
		page := fetch("shellcn_paging", cursor)
		pages++
		if len(page.Items) == 0 {
			t.Fatalf("page %d after a non-empty cursor was empty", pages)
		}
		if page.NextCursor != "" && len(page.Items) != limit {
			t.Fatalf("page %d is short (%d rows) but still advertises a next cursor", pages, len(page.Items))
		}
		if page.NextCursor == cursor {
			t.Fatalf("cursor %q did not advance", cursor)
		}
		if page.Total != nil {
			t.Fatalf("expected Total to stay omitted on page %d, got %d", pages, *page.Total)
		}
		collect(page)
		cursor = page.NextCursor
	}
	if pages != seeded/limit {
		t.Fatalf("expected %d pages of %d rows, got %d", seeded/limit, limit, pages)
	}
	if len(order) != seeded {
		t.Fatalf("expected paging to cover %d rows, got %d", seeded, len(order))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("row id %d returned %d times across pages (overlap)", id, n)
		}
	}
	for i := range order {
		if order[i] != int64(i+1) {
			t.Fatalf("gap at position %d: expected id %d, got %d", i, i+1, order[i])
		}
	}

	// A small table still fits in one page, so its size is exact and free.
	small := fetch("shellcn_paging_small", "")
	if len(small.Items) != 3 || small.NextCursor != "" {
		t.Fatalf("expected the small table in one terminal page, got %d rows cursor=%q", len(small.Items), small.NextCursor)
	}
	if small.Total == nil || *small.Total != 3 {
		t.Fatalf("expected an exact total of 3 for the small table, got %v", small.Total)
	}

	// The exact count is still reachable, but only when the caller opts in.
	exact, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, bigParams,
		url.Values{
			"limit": {strconv.Itoa(limit)}, "sort": {"id"},
			"filter." + sqldb.CountFilterKey: {sqldb.CountExact},
		}, nil))
	if err != nil {
		t.Fatalf("table rows with exact count: %v", err)
	}
	counted := exact.(plugin.Page[plugin.TableRow])
	if counted.Total == nil || *counted.Total != seeded {
		t.Fatalf("expected an opt-in exact total of %d, got %v", seeded, counted.Total)
	}
	if len(counted.Items) != limit {
		t.Fatalf("an exact count must not widen the page: got %d rows", len(counted.Items))
	}
}

func rowMutationRC(ctx context.Context, s *Session, params map[string]string, body map[string]any) *plugin.RequestContext {
	raw, _ := json.Marshal(body)
	return plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, params, nil, raw)
}

func integrationConfig(ctx context.Context, t *testing.T) map[string]any {
	t.Helper()
	if raw := os.Getenv("SHELLCN_POSTGRESQL_DSN"); raw != "" {
		return configFromDSN(t, raw)
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker CLI unavailable and SHELLCN_POSTGRESQL_DSN is not set")
	}
	name := "shellcn-postgres-it-" + time.Now().UTC().Format("20060102150405")
	run(ctx, t, "docker", "run", "-d", "--rm", "--name", name,
		"-e", "POSTGRES_PASSWORD=shellcn",
		"-e", "POSTGRES_DB=shellcn",
		"-p", "127.0.0.1::5432",
		"postgres:16-alpine", "postgres", "-c", "max_prepared_transactions=10")
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_ = exec.CommandContext(cleanupCtx, "docker", "rm", "-f", name).Run()
	})
	out := run(ctx, t, "docker", "port", name, "5432/tcp")
	host, portText, ok := strings.Cut(strings.TrimSpace(out), ":")
	if !ok {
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
		"username":  "postgres",
		"password":  "shellcn",
		"tls_mode":  "disable",
		"read_only": false,
	}
	deadline := time.Now().Add(30 * time.Second)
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
			t.Fatalf("postgres container did not become ready: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func configFromDSN(t *testing.T, raw string) map[string]any {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse SHELLCN_POSTGRESQL_DSN: %v", err)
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
		"tls_mode":  cmp.Or(u.Query().Get("sslmode"), "disable"),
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

func hasEdge(g sqldb.GraphPayload, source, target string) bool {
	for _, e := range g.Edges {
		if e.Source == source && e.Target == target {
			return true
		}
	}
	return false
}

// A role granted SELECT on only some columns sees only those columns in the
// relation graph, never the names of the columns it cannot read, not even as
// the ends of a foreign key.
func assertColumnPrivilegesLimitTheGraph(ctx context.Context, t *testing.T, cfg map[string]any, pool *pgxpool.Pool) {
	t.Helper()
	const role = "shellcn_colpriv"
	if _, err := pool.Exec(ctx, `DROP ROLE IF EXISTS `+role+`; CREATE ROLE `+role+` LOGIN PASSWORD 'colpriv';
GRANT SELECT (id, name) ON public.shellcn_people TO `+role+`;
CREATE TABLE IF NOT EXISTS public.shellcn_colpriv_notes (id serial PRIMARY KEY, author_id int REFERENCES public.shellcn_people(id));
GRANT SELECT (id) ON public.shellcn_colpriv_notes TO `+role); err != nil {
		t.Fatalf("create column-privileged role: %v", err)
	}
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = pool.Exec(cctx, `DROP TABLE IF EXISTS public.shellcn_colpriv_notes; REVOKE ALL ON public.shellcn_people FROM `+role+`; DROP ROLE IF EXISTS `+role)
	})
	limited := maps.Clone(cfg)
	limited["username"], limited["password"] = role, "colpriv"
	sess, err := connect(ctx, plugin.ConnectConfig{Config: limited, Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect as %s: %v", role, err)
	}
	defer func() { _ = sess.Close() }()
	graph, err := relationGraph(plugin.NewRequestContext(ctx, plugin.User{}, sess.(*Session), nil, url.Values{"p.schema": {"public"}}, nil))
	if err != nil {
		t.Fatalf("relation graph as %s: %v", role, err)
	}
	payload := graph.(sqldb.GraphPayload)
	if key := graphFieldKey(payload, "public.shellcn_people", "name"); key == "<missing>" {
		t.Fatalf("a granted column must stay in the graph: %#v", payload)
	}
	if key := graphFieldKey(payload, "public.shellcn_people", "password"); key != "<missing>" {
		t.Fatalf("a column without SELECT must not be listed, got key %q", key)
	}
	for _, e := range payload.Edges {
		if e.SourceField == "author_id" || strings.Contains(e.Label, "author_id") {
			t.Fatalf("a foreign key on a column without SELECT must not be drawn: %#v", e)
		}
	}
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
