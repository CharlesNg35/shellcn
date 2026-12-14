package postgresql

import (
	"errors"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

var gridCols = []string{"id", "email", "api_token"}

func searchReq(term string) plugin.PageRequest {
	return plugin.PageRequest{Filter: map[string]string{"q": term}}
}

func TestRowsWhereSearchSkipsRedactedColumns(t *testing.T) {
	where, args, next, err := rowsWhere(dialect, searchReq("50%_off"), gridCols, plugin.DefaultColumnMask())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(where, "api_token") || !strings.Contains(where, `"email"`) {
		t.Fatalf("search must read only unredacted columns: %s", where)
	}
	if strings.Contains(where, "t::text") || strings.Contains(where, " AS t") {
		t.Fatalf("search must not match the whole row: %s", where)
	}
	if len(args) != 2 || args[0] != "%50!%!_off%" || next != 3 {
		t.Fatalf("args = %v next = %d", args, next)
	}
	if !strings.Contains(where, "ESCAPE '!'") {
		t.Fatalf("search must escape LIKE wildcards: %s", where)
	}
}

func TestRowsWhereSearchOnAllRedactedTableMatchesNothing(t *testing.T) {
	where, args, _, err := rowsWhere(dialect, searchReq("zq"), []string{"password", "api_token"}, plugin.DefaultColumnMask())
	if err != nil {
		t.Fatal(err)
	}
	if where != " WHERE "+sqldb.NoMatch || len(args) != 0 {
		t.Fatalf("where = %q args = %v", where, args)
	}
}

func TestRowsWhereRefusesAliasRedactedAndUnknownFields(t *testing.T) {
	for _, req := range []plugin.PageRequest{
		{Where: []plugin.ColumnFilter{{Field: "t", Op: plugin.FilterContains, Value: "x"}}},
		{Sort: []plugin.SortKey{{Field: "t", Desc: true}}},
		{Where: []plugin.ColumnFilter{{Field: "api_token", Op: plugin.FilterStarts, Value: "zq"}}},
		{Sort: []plugin.SortKey{{Field: "api_token"}}},
	} {
		if _, _, _, err := rowsWhere(dialect, req, gridCols, plugin.DefaultColumnMask()); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("%+v: err = %v", req, err)
		}
	}
}
