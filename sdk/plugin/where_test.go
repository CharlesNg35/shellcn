package plugin

import (
	"context"
	"errors"
	"net/url"
	"testing"
)

func TestParseColumnFilter(t *testing.T) {
	f, err := ParseColumnFilter("name", "contains:a:b")
	if err != nil || f.Op != FilterContains || f.Value != "a:b" {
		t.Fatalf("contains = %+v, %v", f, err)
	}
	f, err = ParseColumnFilter("x", "NULL:ignored")
	if err != nil || f.Op != FilterNull || f.Value != "" {
		t.Fatalf("null = %+v, %v", f, err)
	}
	if _, err := ParseColumnFilter("x", "like:%"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unknown op must be invalid input, got %v", err)
	}
	if _, err := ParseColumnFilter(" ", "eq:1"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("blank field must be invalid input, got %v", err)
	}
}

func TestWhereRows(t *testing.T) {
	rows := []map[string]any{
		{"name": "alpha", "n": "10", "note": nil},
		{"name": "Beta", "n": 9, "note": "x"},
		{"name": "gamma", "n": 100.5, "note": ""},
	}
	cases := []struct {
		f    ColumnFilter
		want []string
	}{
		{ColumnFilter{Field: "n", Op: FilterGt, Value: "9"}, []string{"alpha", "gamma"}},
		{ColumnFilter{Field: "n", Op: FilterLte, Value: "10"}, []string{"alpha", "Beta"}},
		{ColumnFilter{Field: "name", Op: FilterEq, Value: "beta"}, []string{"Beta"}},
		{ColumnFilter{Field: "name", Op: FilterStarts, Value: "GA"}, []string{"gamma"}},
		{ColumnFilter{Field: "name", Op: FilterEnds, Value: "ta"}, []string{"Beta"}},
		{ColumnFilter{Field: "name", Op: FilterNotContains, Value: "a"}, nil},
		{ColumnFilter{Field: "note", Op: FilterNull}, []string{"alpha", "gamma"}},
		{ColumnFilter{Field: "note", Op: FilterNotNull}, []string{"Beta"}},
		{ColumnFilter{Field: "note", Op: FilterNe, Value: "x"}, []string{"alpha", "gamma"}},
	}
	for _, c := range cases {
		got := WhereRows(rows, []ColumnFilter{c.f})
		names := make([]string, 0, len(got))
		for _, r := range got {
			names = append(names, r["name"].(string))
		}
		if len(names) != len(c.want) {
			t.Errorf("%+v = %v, want %v", c.f, names, c.want)
			continue
		}
		for i := range names {
			if names[i] != c.want[i] {
				t.Errorf("%+v = %v, want %v", c.f, names, c.want)
				break
			}
		}
	}
}

func TestLikePattern(t *testing.T) {
	if got := LikePattern(FilterContains, `50%_off\`, '\\'); got != `%50\%\_off\\%` {
		t.Errorf("contains = %q", got)
	}
	if got := LikePattern(FilterStarts, "ab", '\\'); got != "ab%" {
		t.Errorf("starts = %q", got)
	}
	if got := LikePattern(FilterEnds, "ab", '\\'); got != "%ab" {
		t.Errorf("ends = %q", got)
	}
}

func TestPageParsesMultiSortAndWhere(t *testing.T) {
	rc := queryRC("/x?sort=-b&sort=a&sort=-b&where.size=gte:10&where.name=contains:x&filter=q")
	p, err := rc.Page()
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Sort) != 2 || p.Sort[0] != (SortKey{Field: "b", Desc: true}) || p.Sort[1] != (SortKey{Field: "a"}) {
		t.Fatalf("sort = %+v", p.Sort)
	}
	if len(p.Where) != 2 || p.Where[0].Field != "name" || p.Where[1] != (ColumnFilter{Field: "size", Op: FilterGte, Value: "10"}) {
		t.Fatalf("where = %+v", p.Where)
	}
	if p.Search() != "q" {
		t.Fatalf("search = %q", p.Search())
	}
	bad := queryRC("/x?where.a=regex:.*")
	if _, err := bad.Page(); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad op = %v", err)
	}
}

func TestPageRowsAppliesEverything(t *testing.T) {
	rows := []map[string]any{
		{"name": "a", "pid": "1001", "grp": "x"},
		{"name": "b", "pid": "98", "grp": "y"},
		{"name": "c", "pid": "120", "grp": "x"},
		{"name": "d", "pid": "7", "grp": "x"},
	}
	rc := queryRC("/x?sort=grp&sort=-pid&where.pid=gt:7&limit=2")
	page, err := PageRows(rc, rows)
	if err != nil {
		t.Fatal(err)
	}
	if *page.Total != 3 || page.NextCursor != "2" || page.Items[0]["name"] != "a" || page.Items[1]["name"] != "c" {
		t.Fatalf("page = %+v", page)
	}
	rc = queryRC("/x?cursor=bad")
	if _, err := PageRows(rc, rows); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad cursor = %v", err)
	}
	rc = queryRC("/x")
	page, _ = PageRows(rc, rows, SortKey{Field: "pid"})
	if page.Items[0]["name"] != "d" || page.Items[3]["name"] != "a" {
		t.Fatalf("default sort must be numeric over numeric text: %+v", page.Items)
	}
}

func TestSortRowsMultiKey(t *testing.T) {
	rows := []map[string]any{
		{"g": "b", "n": 1}, {"g": "a", "n": 2}, {"g": "b", "n": 3}, {"g": "a", "n": 1},
	}
	SortRows(rows, []SortKey{{Field: "g"}, {Field: "n", Desc: true}})
	want := [][2]any{{"a", 2}, {"a", 1}, {"b", 3}, {"b", 1}}
	for i, w := range want {
		if rows[i]["g"] != w[0] || rows[i]["n"] != w[1] {
			t.Fatalf("row %d = %v", i, rows[i])
		}
	}
}

func queryRC(target string) *RequestContext {
	u, _ := url.Parse(target)
	return NewRequestContext(context.Background(), User{}, nil, nil, u.Query(), nil)
}
