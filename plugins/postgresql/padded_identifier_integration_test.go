package postgresql

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A name with surrounding spaces is its own object: browsing and dropping it
// must never reach its trimmed twin.
func TestPostgreSQLPaddedNamesAreExactIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s := connectIntegration(ctx, t, integrationConfig(ctx, t), map[string]any{"read_only": false})
	pool, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	const twin, padded, table = "it_prod", " it_prod ", " padded "
	drop := func() {
		cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_, _ = pool.Exec(cleanup, "DROP SCHEMA IF EXISTS "+sqldb.QuoteIdent(twin)+" CASCADE; DROP SCHEMA IF EXISTS "+sqldb.QuoteIdent(padded)+" CASCADE")
	}
	drop()
	t.Cleanup(drop)
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+sqldb.QuoteIdent(twin)+"; CREATE SCHEMA "+sqldb.QuoteIdent(padded)+
		"; CREATE TABLE "+sqldb.Qualified(padded, table)+" (id int); INSERT INTO "+sqldb.Qualified(padded, table)+" VALUES (7)"); err != nil {
		t.Fatalf("seed: %v", err)
	}

	query := url.Values{"p.schema": {padded}, "p.table": {table}}
	rows, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, query, nil))
	if err != nil {
		t.Fatalf("browse the padded table: %v", err)
	}
	if items := rows.(plugin.Page[plugin.TableRow]).Items; len(items) != 1 {
		t.Fatalf("rows = %#v", items)
	}

	if _, err := pool.Exec(ctx, "DROP TABLE "+sqldb.Qualified(padded, table)); err != nil {
		t.Fatalf("empty the padded schema: %v", err)
	}
	if _, err := dropSchema(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, url.Values{"p.schema": {padded}}, nil)); err != nil {
		t.Fatalf("drop the padded schema: %v", err)
	}
	var left []string
	r, err := pool.Query(ctx, "SELECT nspname FROM pg_namespace WHERE nspname IN ($1, $2)", twin, padded)
	if err != nil {
		t.Fatalf("list schemas: %v", err)
	}
	for r.Next() {
		var name string
		if err := r.Scan(&name); err != nil {
			t.Fatalf("scan: %v", err)
		}
		left = append(left, name)
	}
	r.Close()
	if len(left) != 1 || left[0] != twin {
		t.Fatalf("schemas left = %q, want only the trimmed twin %q", left, twin)
	}
}
