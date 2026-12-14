package mysql

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestMySQLCompletionPastTheColumnCapIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_MYSQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MYSQL_INTEGRATION=1 to run against MySQL or MariaDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cfg := integrationConfig(ctx, t)
	s := connectIntegration(ctx, t, cfg, nil)
	base := fmt.Sprint(cfg["database"])
	suffix := fmt.Sprint(time.Now().UnixNano())
	big, probe := "a_completion_"+suffix, "completion_probe_"+suffix
	const tables, width = 55, 1000
	cols := make([]string, width)
	for i := range cols {
		cols[i] = fmt.Sprintf("c%d INT", i)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%.80s: %v", q, err)
		}
	}
	exec("CREATE DATABASE `" + big + "`")
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 60*time.Second)
		defer done()
		_, _ = s.db.ExecContext(cleanup, "DROP DATABASE `"+big+"`")
		_, _ = s.db.ExecContext(cleanup, "DROP TABLE `"+base+"`.`"+probe+"`")
	})
	for i := range tables {
		exec(fmt.Sprintf("CREATE TABLE `%s`.t%02d (%s)", big, i, strings.Join(cols, ", ")))
	}
	exec("CREATE TABLE `" + base + "`.`" + probe + "` (id BIGINT PRIMARY KEY, email TEXT NOT NULL)")

	complete := func(params url.Values) (plugin.CompletionCatalog, error) {
		out, err := completionRoute(plugin.NewRequestContext(ctx, plugin.User{}, s, nil, params, nil))
		if err != nil {
			return plugin.CompletionCatalog{}, err
		}
		return out.(plugin.CompletionCatalog), nil
	}
	cat, err := complete(nil)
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
	if perTable[base+"."+probe] != 2 {
		t.Fatalf("the default database's table has %d columns in the catalog, want both", perTable[base+"."+probe])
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
	if len(one.Items) != width || one.Items[0].Parent != left || one.Items[0].Label != "c0" {
		t.Fatalf("on-demand columns of %s: %d items, first %+v", left, len(one.Items), one.Items[0])
	}
	if _, err := complete(url.Values{"p." + plugin.CompletionRelationParam: {"no_dot"}}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("a relation without a database: %v", err)
	}
}
