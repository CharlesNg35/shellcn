package mysql

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestMySQLQuotedIdentifiersIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_MYSQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MYSQL_INTEGRATION=1 to run against MySQL or MariaDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	sess, err := connect(ctx, plugin.ConnectConfig{Config: integrationConfig(ctx, t), Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)

	database := "shellcn it `" + strconv.FormatInt(time.Now().UnixNano()%1e9, 10)
	const table, column = "Mixed Case Table", "Ünï `col`"
	for _, stmt := range []string{
		"CREATE DATABASE " + quoteIdent(database),
		"CREATE TABLE " + qualified(database, table) + " (id bigint PRIMARY KEY, " + quoteIdent(column) + " text)",
		"INSERT INTO " + qualified(database, table) + " VALUES (1, 'one'), (2, 'two')",
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = s.db.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+quoteIdent(database))
	})

	params := map[string]string{"database": database, "table": table}
	cols, err := tableColumnsRoute(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, nil))
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	if items := cols.(plugin.Page[plugin.TableRow]).Items; len(items) != 2 || items[1]["name"] != column {
		t.Fatalf("columns = %#v", items)
	}
	rows, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, params, url.Values{"sort": {column}}, nil))
	if err != nil {
		t.Fatalf("rows: %v", err)
	}
	if items := rows.(plugin.Page[plugin.TableRow]).Items; len(items) != 2 {
		t.Fatalf("rows = %#v", items)
	}
	for label, fn := range map[string]func(*plugin.RequestContext) (any, error){
		"indexes": tableIndexes, "constraints": tableConstraints, "ddl": tableDDL,
	} {
		if _, err := fn(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, nil)); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
}
