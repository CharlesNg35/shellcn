package postgresql

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestPostgreSQLCompletionPastTheColumnCapIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s := connectIntegration(ctx, t, integrationConfig(ctx, t), nil)
	pool, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	big, probe := "a_completion_"+suffix, "completion_probe_"+suffix
	const tables, width = 55, 1000
	cols := make([]string, width)
	for i := range cols {
		cols[i] = fmt.Sprintf("c%d int", i)
	}
	var ddl strings.Builder
	fmt.Fprintf(&ddl, "CREATE SCHEMA %s;", big)
	for i := range tables {
		fmt.Fprintf(&ddl, "CREATE TABLE %s.t%02d (%s);", big, i, strings.Join(cols, ", "))
	}
	fmt.Fprintf(&ddl, "CREATE TABLE public.%s (id bigint PRIMARY KEY, email text NOT NULL);", probe)
	if _, err := pool.Exec(ctx, ddl.String()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		_, _ = pool.Exec(cleanup, fmt.Sprintf("DROP SCHEMA %s CASCADE; DROP TABLE public.%s", big, probe))
	})

	complete := func(params url.Values) (plugin.CompletionCatalog, error) {
		out, err := completionRoute(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, params, nil))
		if err != nil {
			return plugin.CompletionCatalog{}, err
		}
		return out.(plugin.CompletionCatalog), nil
	}
	cat, err := complete(url.Values{"p.schema": {"public"}})
	if err != nil {
		t.Fatal(err)
	}
	perTable := map[string]int{}
	for _, item := range cat.Items {
		if item.Kind == plugin.CompletionColumn {
			perTable[item.Parent]++
		}
	}
	if !cat.ColumnsOnDemand {
		t.Fatalf("a catalog past the column cap does not offer columns on demand (%d tables with columns)", len(perTable))
	}
	if perTable["public."+probe] != 2 {
		t.Fatalf("the picked schema's table has %d columns in the catalog, want both", perTable["public."+probe])
	}
	left := ""
	for i := range tables {
		parent := fmt.Sprintf("%s.t%02d", big, i)
		switch perTable[parent] {
		case width:
		case 0:
			left = parent
		default:
			t.Fatalf("%s is cut at %d of %d columns", parent, perTable[parent], width)
		}
	}
	if left == "" {
		t.Fatal("no table was left to complete on demand")
	}

	one, err := complete(url.Values{"p." + plugin.CompletionRelationParam: {left}})
	if err != nil {
		t.Fatal(err)
	}
	if len(one.Items) != width || one.Items[0].Parent != left || one.Items[0].Label != "c0" || one.Items[0].Detail != "integer" {
		t.Fatalf("on-demand columns of %s: %d items, first %+v", left, len(one.Items), one.Items[0])
	}
	if _, err := complete(url.Values{"p." + plugin.CompletionRelationParam: {"no_dot"}}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("a relation without a schema: %v", err)
	}
	if sqldb.CatalogColumnCap >= tables*width {
		t.Fatalf("the seeded schema no longer exceeds the column cap %d", sqldb.CatalogColumnCap)
	}
}
