package sqldb

import (
	"errors"
	"reflect"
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

func TestCheckViewColumnsBlocksRedactedColumns(t *testing.T) {
	patterns := []string{"password"}
	if err := CheckViewColumns(plugin.PageRequest{Sort: []plugin.SortKey{{Field: "password"}}}, patterns); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("sort on redacted = %v", err)
	}
	if err := CheckViewColumns(plugin.PageRequest{Where: []plugin.ColumnFilter{{Field: "password", Op: plugin.FilterStarts, Value: "a"}}}, patterns); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("filter on redacted = %v", err)
	}
	if err := CheckViewColumns(plugin.PageRequest{Sort: []plugin.SortKey{{Field: "name"}}}, patterns); err != nil {
		t.Fatalf("plain sort = %v", err)
	}
	if TieBreak([]string{"password"}, patterns) != nil || len(TieBreak([]string{"id"}, patterns)) != 1 {
		t.Fatal("tie-break must skip redacted keys")
	}
}
