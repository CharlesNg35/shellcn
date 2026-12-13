package sqldb

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestSplitParamsKeepsNestedAndQuotedCommas(t *testing.T) {
	got := SplitParams(`a integer, b text DEFAULT 'x,y', c numeric(10,2), VARIADIC d text[]`)
	want := []string{"a integer", "b text DEFAULT 'x,y'", "c numeric(10,2)", "VARIADIC d text[]"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SplitParams = %#v, want %#v", got, want)
	}
	if got := SplitParams("  "); len(got) != 0 {
		t.Fatalf("empty list = %#v", got)
	}
}

func TestCatalogGroupsOverloadsAndTypesColumns(t *testing.T) {
	cat := NewCatalog("public")
	cat.Namespace("public", "schema")
	cat.Namespace("public", "schema")
	cat.Table("public", "orders", false, "Customer orders")
	cat.Column("public", "orders", "id", "bigint", "primary key")
	cat.Column("public", "orders", "note", "text", "")
	cat.Function("round", []string{"numeric"}, "numeric", "")
	cat.Function("round", []string{"numeric", "integer"}, "numeric", "")
	got := cat.Result()
	if got.DefaultNamespace != "public" || got.Truncated {
		t.Fatalf("catalog header = %+v", got)
	}
	byLabel := map[string]plugin.CompletionItem{}
	for _, item := range got.Items {
		byLabel[item.Label] = item
	}
	if len(got.Items) != 5 {
		t.Fatalf("items = %d, want 5 (namespace, table, 2 columns, 1 function): %+v", len(got.Items), got.Items)
	}
	id := byLabel["id"]
	if id.Kind != plugin.CompletionColumn || id.Parent != "public.orders" || id.Detail != "bigint" || id.Info != "bigint · primary key" {
		t.Fatalf("column = %+v", id)
	}
	if note := byLabel["note"]; note.Info != "text" {
		t.Fatalf("column without notes = %+v", note)
	}
	if round := byLabel["round"]; len(round.Signatures) != 2 || round.Kind != plugin.CompletionFunction {
		t.Fatalf("function = %+v", round)
	}
	if orders := byLabel["orders"]; orders.Parent != "public" || orders.Info != "Customer orders" {
		t.Fatalf("table = %+v", orders)
	}
}

func TestCatalogMarksTruncatedPastTheColumnCap(t *testing.T) {
	cat := NewCatalog("")
	for i := 0; i <= CatalogColumnCap; i++ {
		cat.Column("s", "t", "c", "int")
	}
	if !cat.Result().Truncated {
		t.Fatal("catalog past the cap is not marked truncated")
	}
}

func TestCatalogCapsTablesAndFunctions(t *testing.T) {
	tables := NewCatalog("")
	for i := 0; i <= CatalogTableCap; i++ {
		tables.Table("s", fmt.Sprintf("t%d", i), false, "")
	}
	if got := tables.Result(); !got.Truncated || len(got.Items) != CatalogTableCap {
		t.Fatalf("tables: truncated=%v items=%d", got.Truncated, len(got.Items))
	}
	functions := NewCatalog("")
	for i := 0; i <= CatalogFunctionCap; i++ {
		functions.Function(fmt.Sprintf("f%d", i), nil, "int", "")
	}
	functions.Function("f0", []string{"x int"}, "int", "")
	got := functions.Result()
	if !got.Truncated || len(got.Items) != CatalogFunctionCap || len(got.Items[0].Signatures) != 2 {
		t.Fatalf("functions: truncated=%v items=%d", got.Truncated, len(got.Items))
	}
}
