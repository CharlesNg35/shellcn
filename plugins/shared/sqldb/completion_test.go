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

func TestCatalogPastTheColumnCapKeepsWholeTablesAndServesTheRestOnDemand(t *testing.T) {
	cat := NewCatalog("public")
	cat.Table("public", "wide", false, "")
	cat.Table("public", "cut", false, "")
	cat.Table("public", "later", false, "")
	for i := 0; i < CatalogColumnCap-2; i++ {
		cat.Column("public", "wide", fmt.Sprintf("c%d", i), "int")
	}
	for _, name := range []string{"id", "name", "email"} {
		cat.Column("public", "cut", name, "text")
	}
	cat.Column("public", "later", "id", "int")
	cat.Function("round", []string{"numeric"}, "numeric", "")
	got := cat.Result()

	if !got.ColumnsOnDemand || got.Truncated {
		t.Fatalf("columnsOnDemand=%v truncated=%v", got.ColumnsOnDemand, got.Truncated)
	}
	perTable := map[string]int{}
	for _, item := range got.Items {
		if item.Kind == plugin.CompletionColumn {
			perTable[item.Parent]++
		}
	}
	if perTable["public.wide"] != CatalogColumnCap-2 || perTable["public.cut"] != 0 || perTable["public.later"] != 0 {
		t.Fatalf("columns per table = %v, want wide whole and the rest left out", perTable)
	}
	if last := got.Items[len(got.Items)-1]; last.Label != "round" {
		t.Fatalf("items after the cut = %+v", last)
	}
}

func TestSplitRelation(t *testing.T) {
	for in, want := range map[string][2]string{"public.orders": {"public", "orders"}, "shop.a.b": {"shop", "a.b"}} {
		ns, table, ok := SplitRelation(in)
		if !ok || ns != want[0] || table != want[1] {
			t.Fatalf("SplitRelation(%q) = %q %q %v", in, ns, table, ok)
		}
	}
	for _, in := range []string{"", "orders", ".orders", "public."} {
		if _, _, ok := SplitRelation(in); ok {
			t.Fatalf("SplitRelation(%q) accepted", in)
		}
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
