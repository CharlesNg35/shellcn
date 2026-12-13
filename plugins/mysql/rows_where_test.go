package mysql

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
	where, args, err := rowsWhere(searchReq("50%_off"), gridCols, sqldb.DefaultRedactColumnPatterns())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(where, "api_token") || !strings.Contains(where, "`email`") {
		t.Fatalf("search must read only unredacted columns: %s", where)
	}
	if len(args) != 2 || args[0] != "%50!%!_off%" || !strings.Contains(where, "ESCAPE '!'") {
		t.Fatalf("search must escape LIKE wildcards: %s %v", where, args)
	}
}

func TestRowsWhereSearchOnAllRedactedTableMatchesNothing(t *testing.T) {
	where, args, err := rowsWhere(searchReq("zq"), []string{"password", "api_token"}, sqldb.DefaultRedactColumnPatterns())
	if err != nil {
		t.Fatal(err)
	}
	if where != " WHERE "+sqldb.NoMatch || len(args) != 0 {
		t.Fatalf("where = %q args = %v", where, args)
	}
}

func TestRowsWhereRefusesRedactedAndUnknownFields(t *testing.T) {
	for _, req := range []plugin.PageRequest{
		{Where: []plugin.ColumnFilter{{Field: "api_token", Op: plugin.FilterStarts, Value: "zq"}}},
		{Sort: []plugin.SortKey{{Field: "api_token"}}},
		{Where: []plugin.ColumnFilter{{Field: "nope", Op: plugin.FilterEq, Value: "1"}}},
	} {
		if _, _, err := rowsWhere(req, gridCols, sqldb.DefaultRedactColumnPatterns()); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("%+v: err = %v", req, err)
		}
	}
}
