package postgresql

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestPostgreSQLQuotedIdentifiersIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	sess, err := connect(ctx, plugin.ConnectConfig{Config: integrationConfig(ctx, t), Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)
	pool, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}

	const schema, table, column = `Odd "Schema"`, "Mixed Case Table", `Ünï "col"`
	qualifiedTable := sqldb.Qualified(schema, table)
	if _, err := pool.Exec(ctx, `
DROP SCHEMA IF EXISTS `+sqldb.QuoteIdent(schema)+` CASCADE;
CREATE SCHEMA `+sqldb.QuoteIdent(schema)+`;
CREATE TABLE `+qualifiedTable+` (id bigint PRIMARY KEY, `+sqldb.QuoteIdent(column)+` text);
INSERT INTO `+qualifiedTable+` VALUES (1, 'one'), (2, 'two')`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, `DROP SCHEMA IF EXISTS `+sqldb.QuoteIdent(schema)+` CASCADE`)
	}()

	params := map[string]string{"schema": schema, "table": table}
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
	const view = "Mixed View"
	if _, err := pool.Exec(ctx, `
CREATE VIEW `+sqldb.Qualified(schema, view)+` AS SELECT 'quoted-view' AS marker;
CREATE VIEW `+sqldb.Qualified(schema, "mixed view")+` AS SELECT 'decoy-view' AS marker`); err != nil {
		t.Fatalf("seed views: %v", err)
	}
	def, err := viewDefinition(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"schema": schema, "table": view}, nil, nil))
	if err != nil {
		t.Fatalf("view definition: %v", err)
	}
	if got := fmt.Sprint(def.(plugin.TableRow)["definition"]); !strings.Contains(got, "quoted-view") {
		t.Fatalf("view definition = %q, want the quoted view's body", got)
	}

	for label, fn := range map[string]func(*plugin.RequestContext) (any, error){
		"indexes": tableIndexes, "constraints": tableConstraints, "ddl": tableDDL,
	} {
		if _, err := fn(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, nil)); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
}
