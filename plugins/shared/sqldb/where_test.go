package sqldb

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

var testDialect = Dialect{QuoteIdent: QuoteIdent, Placeholder: DollarPlaceholder, Identifiers: Identifiers{MaxBytes: 63}}

func TestWhereClauseBindsEveryValue(t *testing.T) {
	clause, args, next, err := testDialect.WhereClause("TEXT", []plugin.ColumnFilter{
		{Field: "name", Op: plugin.FilterContains, Value: "50%_x"},
		{Field: "age", Op: plugin.FilterGte, Value: "18"},
		{Field: "note", Op: plugin.FilterNull},
		{Field: "kind", Op: plugin.FilterNe, Value: "a"},
		{Field: "tag", Op: plugin.FilterNotContains, Value: "z"},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := `UPPER(CAST("name" AS TEXT)) LIKE UPPER($2) ESCAPE '!' AND "age" >= $3 AND "note" IS NULL AND ("kind" <> $4 OR "kind" IS NULL) AND ("tag" IS NULL OR NOT UPPER(CAST("tag" AS TEXT)) LIKE UPPER($5) ESCAPE '!')`
	if clause != want {
		t.Fatalf("clause =\n%s\nwant\n%s", clause, want)
	}
	if !reflect.DeepEqual(args, []any{"%50!%!_x%", "18", "a", "%z%"}) || next != 6 {
		t.Fatalf("args = %#v next = %d", args, next)
	}
}

func TestWhereClauseRejectsBadIdentifier(t *testing.T) {
	if _, _, _, err := testDialect.WhereClause("TEXT", []plugin.ColumnFilter{{Field: " ", Op: plugin.FilterEq}}, 1); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("err = %v", err)
	}
}

func TestOrderByAppendsTieBreak(t *testing.T) {
	got, err := testDialect.OrderBy([]plugin.SortKey{{Field: "b", Desc: true}, {Field: "id"}}, []string{"id", "tenant"})
	if err != nil {
		t.Fatal(err)
	}
	if got != ` ORDER BY "b" DESC, "id" ASC, "tenant" ASC` {
		t.Fatalf("order = %q", got)
	}
	if got, _ := testDialect.OrderBy(nil, nil); got != "" {
		t.Fatalf("empty order = %q", got)
	}
}

func TestCheckViewColumnsBlocksRedactedAndUnknownColumns(t *testing.T) {
	patterns := []string{"password"}
	cols := []string{"id", "name", "password"}
	rejected := []plugin.PageRequest{
		{Sort: []plugin.SortKey{{Field: "password"}}},
		{Where: []plugin.ColumnFilter{{Field: "password", Op: plugin.FilterStarts, Value: "a"}}},
		// A table alias resolves to the whole row, redacted columns included.
		{Where: []plugin.ColumnFilter{{Field: "t", Op: plugin.FilterContains, Value: "hunter2"}}},
		{Sort: []plugin.SortKey{{Field: "t", Desc: true}}},
		{Where: []plugin.ColumnFilter{{Field: "missing", Op: plugin.FilterEq, Value: "1"}}},
	}
	for _, req := range rejected {
		if err := CheckViewColumns(req, cols, patterns); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("%+v: err = %v", req, err)
		}
	}
	if err := CheckViewColumns(plugin.PageRequest{Sort: []plugin.SortKey{{Field: "name"}}, Where: []plugin.ColumnFilter{{Field: "id", Op: plugin.FilterEq, Value: "1"}}}, cols, patterns); err != nil {
		t.Fatalf("plain sort and filter = %v", err)
	}
	if TieBreak([]string{"password"}, patterns) != nil || len(TieBreak([]string{"id"}, patterns)) != 1 {
		t.Fatal("tie-break must skip redacted keys")
	}
}

func TestSearchableColumnsSkipRedacted(t *testing.T) {
	got := SearchableColumns([]string{"id", "password", "api_token", "name"}, []string{"password", "token"})
	if strings.Join(got, ",") != "id,name" {
		t.Fatalf("searchable = %v", got)
	}
	where, args := testDialect.SearchClause("TEXT", got, "x", 1)
	if strings.Contains(where, "password") || len(args) != 2 {
		t.Fatalf("search = %q %v", where, args)
	}
}

func TestSearchClauseEscapesWildcardsAndMatchesNothingWithoutColumns(t *testing.T) {
	where, args := testDialect.SearchClause("TEXT", []string{"name"}, "a%b_c!", 1)
	if !strings.Contains(where, "ESCAPE '!'") || len(args) != 1 || args[0] != "%a!%b!_c!!%" {
		t.Fatalf("search = %q %v", where, args)
	}
	if where, args := testDialect.SearchClause("TEXT", nil, "x", 1); where != NoMatch || args != nil {
		t.Fatalf("no columns = %q %v", where, args)
	}
	if where, _ := testDialect.SearchClause("TEXT", nil, "  ", 1); where != "" {
		t.Fatalf("empty term = %q", where)
	}
}
