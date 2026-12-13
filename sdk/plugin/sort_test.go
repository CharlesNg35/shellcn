package plugin

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestSortRows(t *testing.T) {
	rows := func() []map[string]any {
		return []map[string]any{
			{"name": "beta", "n": 2},
			{"name": "Alpha", "n": 10},
			{"name": "gamma", "n": 1},
		}
	}

	asc := SortRows(rows(), []SortKey{{Field: "name"}})
	if asc[0]["name"] != "Alpha" || asc[1]["name"] != "beta" || asc[2]["name"] != "gamma" {
		t.Errorf("text asc (case-insensitive) = %v", names(asc))
	}

	desc := SortRows(rows(), []SortKey{{Field: "name", Desc: true}})
	if desc[0]["name"] != "gamma" || desc[2]["name"] != "Alpha" {
		t.Errorf("text desc = %v", names(desc))
	}

	// Numbers compare numerically, not lexically (10 > 2, not "10" < "2").
	num := SortRows(rows(), []SortKey{{Field: "n"}})
	if num[0]["n"] != 1 || num[1]["n"] != 2 || num[2]["n"] != 10 {
		t.Errorf("numeric asc = %v", num)
	}

	if got := SortRows(rows(), nil); got[0]["name"] != "beta" {
		t.Errorf("no keys should leave order unchanged, got %v", names(got))
	}
}

func names(rows []map[string]any) []any {
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = r["name"]
	}
	return out
}

func sortedField(rows []map[string]any, field string, desc bool) []any {
	SortRows(rows, []SortKey{{Field: field, Desc: desc}})
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = r[field]
	}
	return out
}

func col(field string, vals ...any) []map[string]any {
	rows := make([]map[string]any, len(vals))
	for i, v := range vals {
		rows[i] = map[string]any{field: v}
	}
	return rows
}

func TestSortRowsIsTypeAware(t *testing.T) {
	cases := []struct {
		name string
		in   []any
		want []any
	}{
		{"pids as text", []any{"1001", "120", "98"}, []any{"98", "120", "1001"}},
		{"bigints past 2^53", []any{"9007199254740993", "9007199254740992", int64(9007199254740994)}, []any{"9007199254740992", "9007199254740993", int64(9007199254740994)}},
		{"numeric text", []any{"10.50", "9.999999999999999999", "-1", "1e3"}, []any{"-1", "9.999999999999999999", "10.50", "1e3"}},
		{"timestamps across zones", []any{"2024-01-01T10:00:00+02:00", "2024-01-01T09:00:00Z", "2024-01-01T08:30:00Z"}, []any{"2024-01-01T10:00:00+02:00", "2024-01-01T08:30:00Z", "2024-01-01T09:00:00Z"}},
		{"empty first, numbers before text", []any{"b", nil, int64(3), "", "a", 2.5}, []any{nil, "", 2.5, int64(3), "a", "b"}},
	}
	for _, c := range cases {
		got := sortedField(col("v", c.in...), "v", false)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCompareCellsIsTransitiveOnMixedColumns(t *testing.T) {
	vals := []any{"10", "9", "10x", "9a", nil, "", int64(3), 2.5, true, "2024-01-01", "Alpha", "alpha"}
	for _, a := range vals {
		for _, b := range vals {
			for _, c := range vals {
				if CompareCells(a, b) <= 0 && CompareCells(b, c) <= 0 && CompareCells(a, c) > 0 {
					t.Fatalf("not transitive: %v <= %v <= %v but %v > %v", a, b, c, a, c)
				}
			}
		}
	}
}

// The browser's compareCells (web/src/lib/compareCells.ts) is tested against
// the same fixture, so client and server sorts agree.
func TestCompareCellsSharedOrder(t *testing.T) {
	raw, err := os.ReadFile("testdata/cell_order.json")
	if err != nil {
		t.Fatal(err)
	}
	var want []any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	rows := make([]map[string]any, len(want))
	for i, v := range want {
		rows[len(want)-1-i] = map[string]any{"v": v}
	}
	SortRows(rows, []SortKey{{Field: "v"}})
	for i, r := range rows {
		if r["v"] != want[i] {
			t.Fatalf("position %d: got %v, want %v", i, r["v"], want[i])
		}
	}
}
