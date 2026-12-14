package sqldb

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestDisplayValueKeepsFloat32Precision(t *testing.T) {
	for _, tc := range []struct {
		in   float32
		want string
	}{{0.1, "0.1"}, {3.14, "3.14"}, {-2.5e-7, "-2.5e-7"}} {
		out, err := json.Marshal(DisplayValue("ratio", tc.in))
		if err != nil || string(out) != tc.want {
			t.Fatalf("float32 %v encoded as %s (%v), want %s", tc.in, out, err, tc.want)
		}
	}
	if got := DisplayValue("ratio", float32(math.NaN())); got != "NaN" {
		t.Fatalf("float32 NaN = %#v", got)
	}
}

func TestDisplayValueKeepsIntegersExactForJavaScript(t *testing.T) {
	cases := map[string]struct {
		in   any
		want any
	}{
		"beyond 2^53":    {int64(9007199254740993), "9007199254740993"},
		"min int64":      {int64(-9223372036854775808), "-9223372036854775808"},
		"max uint64":     {uint64(18446744073709551615), "18446744073709551615"},
		"safe int stays": {int64(9007199254740991), int64(9007199254740991)},
		"NaN":            {math.NaN(), "NaN"},
		"infinity":       {math.Inf(-1), "-Infinity"},
	}
	for name, tc := range cases {
		if got := DisplayValue("v", tc.in); got != tc.want {
			t.Errorf("%s: DisplayValue(%v) = %#v, want %#v", name, tc.in, got, tc.want)
		}
	}
}

func TestRowMutationBindsNumbersExactly(t *testing.T) {
	var m RowMutation
	if err := json.Unmarshal([]byte(`{"key":{"id":9007199254740993},"values":{"amount":12345678901234567890.0123456789,"n":7}}`), &m); err != nil {
		t.Fatal(err)
	}
	_, args, err := (Dialect{Placeholder: DollarPlaceholder}).Update("t", m.Key, m.Values)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{"12345678901234567890.0123456789", int64(7), int64(9007199254740993)}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %#v, want %#v", args, want)
	}
}

func TestTableColumnTypeUsesExactFamilies(t *testing.T) {
	cases := map[string]plugin.ColumnType{
		"bigint":                   plugin.ColumnNumber,
		"bigint unsigned":          plugin.ColumnNumber,
		"decimal(30,10)":           plugin.ColumnNumber,
		"interval":                 plugin.ColumnText,
		"point":                    plugin.ColumnText,
		"int4range":                plugin.ColumnText,
		"time without time zone":   plugin.ColumnText,
		"timestamp with time zone": plugin.ColumnDateTime,
		"date":                     plugin.ColumnDateTime,
		"jsonb":                    plugin.ColumnJSON,
		"boolean":                  plugin.ColumnBool,
		"character varying":        plugin.ColumnText,
	}
	for in, want := range cases {
		if got := TableColumnType(in); got != want {
			t.Errorf("TableColumnType(%q) = %q, want %q", in, got, want)
		}
	}
	row := plugin.TableRow{}
	AnnotateTableColumn(row, "bytea", false)
	if row["readOnly"] != true || row["editable"] != false {
		t.Fatalf("binary column must be read-only: %#v", row)
	}
}

func TestJSONDocumentsAreSentAndBoundAsTheirText(t *testing.T) {
	doc := `{"big": 9223372036854775809, "huge": 1e400}`
	if got := DisplayValue("doc", json.RawMessage(doc)); got != plugin.JSONText(doc) {
		t.Fatalf("DisplayValue = %#v", got)
	}
	d := pgDialect().WithJSON(JSONColumns{"doc": true})
	wire := map[string]any{plugin.JSONTextKey: doc}
	_, args, err := d.Insert(`"t"`, map[string]any{"doc": wire, "label": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if args[0] != doc {
		t.Fatalf("json column bound %#v, want the exact text", args[0])
	}
	if _, _, err := d.Insert(`"t"`, map[string]any{"label": wire}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("an object for a non-JSON column must be invalid input, not a driver error: %v", err)
	}
	if _, args, err := d.Insert(`"t"`, map[string]any{"doc": map[string]any{"a": 1}}); err != nil || !reflect.DeepEqual(args[0], map[string]any{"a": 1}) {
		t.Fatalf("a JSON column still takes a plain object: %#v %v", args, err)
	}
	_, _, err = d.Update(`"t"`, map[string]any{"id": 1}, map[string]any{"doc": map[string]any{plugin.JSONTextKey: "{oops"}})
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("invalid JSON text must be refused, got %v", err)
	}
}

func TestJSONColumnsFilterAsDocumentsAndSortAsText(t *testing.T) {
	d := pgDialect()
	d.JSONEqual = func(col, ph string) string { return col + "::jsonb = " + ph + "::jsonb" }
	d.JSONText = func(col string) string { return "LOWER(" + col + "::text)" }
	d = d.WithJSON(JSONColumns{"doc": true})
	where, _, _, err := d.WhereClause("TEXT", []plugin.ColumnFilter{
		{Field: "doc", Op: plugin.FilterEq, Value: `{"a":1}`},
		{Field: "doc", Op: plugin.FilterNe, Value: "{oops"},
		{Field: "label", Op: plugin.FilterEq, Value: `{"a":1}`},
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := `"doc"::jsonb = $1::jsonb AND (NOT (CAST("doc" AS TEXT) = $2) OR "doc" IS NULL) AND "label" = $3`
	if where != want {
		t.Fatalf("where =\n%s\nwant\n%s", where, want)
	}
	order, err := d.OrderBy([]plugin.SortKey{{Field: "doc"}, {Field: "label", Desc: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := ` ORDER BY LOWER("doc"::text) ASC, "label" DESC`; order != want {
		t.Fatalf("order = %q, want %q", order, want)
	}
}

func TestSortPlacesNullsAsTheGridDoes(t *testing.T) {
	d := pgDialect()
	d.NullOrder = func(desc bool) string {
		if desc {
			return " NULLS LAST"
		}
		return " NULLS FIRST"
	}
	keys := []plugin.SortKey{{Field: "note"}, {Field: "id", Desc: true}, {Field: "name", Desc: true}}
	order, err := d.OrderBy(keys, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := ` ORDER BY "note" ASC NULLS FIRST, "id" DESC NULLS LAST, "name" DESC NULLS LAST`; order != want {
		t.Fatalf("unknown nullability: %q", order)
	}
	order, _ = d.WithNullable(map[string]bool{"note": true, "name": true}).OrderBy(keys, []string{"id"})
	if want := ` ORDER BY "note" ASC NULLS FIRST, "id" DESC, "name" DESC NULLS LAST`; order != want {
		t.Fatalf("a NOT NULL key keeps its plain order: %q", order)
	}
	if order, _ := pgDialect().OrderBy(keys[:1], nil); order != ` ORDER BY "note" ASC` {
		t.Fatalf("a dialect without NullOrder: %q", order)
	}
}
