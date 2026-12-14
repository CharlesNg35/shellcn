package export

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func init() { pagePace = rate.Inf }

func serve(t *testing.T, spec Spec, pager Pager) (string, Result, error) {
	t.Helper()
	w := httptest.NewRecorder()
	res, err := Serve(context.Background(), w, spec, pager)
	return w.Body.String(), res, err
}

func pagesOf(all ...[]map[string]any) Pager {
	return func(_ context.Context, cursor string, _ int) ([]map[string]any, string, error) {
		i, _ := strconv.Atoi(cursor)
		next := ""
		if i+1 < len(all) {
			next = strconv.Itoa(i + 1)
		}
		return all[i], next, nil
	}
}

func TestCSVGuardsFormulasAndKeepsNumbersExact(t *testing.T) {
	rows := []map[string]any{{
		"a": "=HYPERLINK(1)", "b": json.Number("12345678901234567890.5"), "c": "-5",
		"d": "x,\"y\"", "e": nil, "f": map[string]any{"k": "<v>"}, "\x00ref": "hidden",
	}}
	body, res, err := serve(t, Spec{Format: CSV, Columns: []string{"a", "b", "c", "d", "e", "f"}}, pagesOf(rows))
	if err != nil || res.Rows != 1 || res.Truncated {
		t.Fatalf("res %+v err %v", res, err)
	}
	want := "\uFEFFa,b,c,d,e,f\r\n\"'=HYPERLINK(1)\",12345678901234567890.5,-5,\"x,\"\"y\"\"\",,\"{\"\"k\"\":\"\"<v>\"\"}\"\r\n"
	if body != want {
		t.Fatalf("csv\n got %q\nwant %q", body, want)
	}
}

func TestColumnsDefaultToTheFirstPageKeysWithoutTheEnvelope(t *testing.T) {
	rows := []map[string]any{{"b": 1, "a": 2, "\x00key": "k"}}
	body, _, _ := serve(t, Spec{Format: NDJSON}, pagesOf(rows))
	if body != "{\"a\":2,\"b\":1}\n" {
		t.Fatalf("ndjson %q", body)
	}
}

func TestJSONIsOneArrayInColumnOrder(t *testing.T) {
	body, _, _ := serve(t, Spec{Format: JSON, Columns: []string{"z", "a"}},
		pagesOf([]map[string]any{{"a": 1, "z": "x"}}, []map[string]any{{"a": 2}}))
	if body != "[\n{\"z\":\"x\",\"a\":1},\n{\"z\":null,\"a\":2}\n]\n" {
		t.Fatalf("json %q", body)
	}
	var out []map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil || len(out) != 2 {
		t.Fatalf("not one array: %v", err)
	}
}

func TestAnExportStopsAtItsRowLimit(t *testing.T) {
	page := []map[string]any{{"n": 1}, {"n": 2}, {"n": 3}}
	body, res, err := serve(t, Spec{Format: NDJSON, MaxRows: 4}, pagesOf(page, page))
	if err != nil || res.Rows != 4 || !res.Truncated || res.Outcome(err) != Truncated {
		t.Fatalf("res %+v err %v", res, err)
	}
	if !strings.HasSuffix(body, "{\"n\":1}\n{\"$export\":{\"truncated\":true,\"rows\":4}}\n") || strings.Count(body, "\n") != 5 {
		t.Fatalf("a truncated NDJSON file must end with its trailer: %q", body)
	}
}

func TestAFailureBeforeTheFirstRowWritesNothing(t *testing.T) {
	boom := errors.New("upstream down")
	w := httptest.NewRecorder()
	res, err := Serve(context.Background(), w, Spec{Format: CSV}, func(context.Context, string, int) ([]map[string]any, string, error) {
		return nil, "", boom
	})
	if !errors.Is(err, boom) || res.Started || w.Body.Len() != 0 || res.Outcome(err) != Failed {
		t.Fatalf("res %+v err %v body %q", res, err, w.Body.String())
	}
}

func TestACancelledExportIsAborted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	pager := func(_ context.Context, cursor string, _ int) ([]map[string]any, string, error) {
		cancel()
		return []map[string]any{{"n": cursor}}, cursor + "x", nil
	}
	res, err := Serve(ctx, httptest.NewRecorder(), Spec{Format: CSV}, pager)
	if res.Outcome(err) != Aborted || !res.Started {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestARepeatedCursorFails(t *testing.T) {
	pager := func(context.Context, string, int) ([]map[string]any, string, error) {
		return []map[string]any{{"n": 1}}, "same", nil
	}
	_, _, err := serve(t, Spec{Format: CSV}, pager)
	if !errors.Is(err, ErrLoop) {
		t.Fatalf("err %v", err)
	}
}

func TestSpecRejectsAnUnknownFormatAndClampsTheLimit(t *testing.T) {
	if _, err := (Spec{Format: "xml"}).Normalize(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("xml: %v", err)
	}
	for _, docs := range [][]string{{""}, {"\x00ref"}, {"other"}, {strings.Repeat("c", maxColumnName+1)}} {
		if _, err := (Spec{Format: CSV, Columns: []string{"doc"}, JSONColumns: docs}).Normalize(); !errors.Is(err, ErrInvalid) {
			t.Errorf("JSON columns %q: %v", docs, err)
		}
	}
	if _, err := (Spec{Format: CSV, Columns: []string{"doc"}, JSONColumns: []string{"doc"}}).Normalize(); err != nil {
		t.Errorf("a listed JSON column: %v", err)
	}
	if _, err := (Spec{Format: CSV, Columns: []string{"\x00ref"}}).Normalize(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("envelope column: %v", err)
	}
	s, _ := Spec{Format: CSV, MaxRows: 5_000_000}.Normalize()
	if s.MaxRows != MaxRowsCap {
		t.Fatalf("max rows %d", s.MaxRows)
	}
	if s, _ := (Spec{Format: CSV}).Normalize(); s.MaxRows != DefaultMaxRows {
		t.Fatalf("default %d", s.MaxRows)
	}
}

// listRoute serves n rows the way one kind of list route pages them.
func listRoute(n int, mode string) func(context.Context, string, int) (ListPage, error) {
	return func(_ context.Context, cursor string, limit int) (ListPage, error) {
		from, _ := strconv.Atoi(cursor)
		if mode == "all" {
			from, limit = 0, n
		}
		to := min(from+limit, n)
		page := ListPage{}
		for i := from; i < to; i++ {
			page.Items = append(page.Items, map[string]any{"i": i})
		}
		switch mode {
		case "cursor":
			if to < n {
				page.NextCursor = strconv.Itoa(to)
			}
		case "offset":
			page.Total = &n
		}
		return page, nil
	}
}

func TestListPagerReadsCursorOffsetAndAllAtOnceRoutes(t *testing.T) {
	const n = 2*PageSize + 17
	for _, mode := range []string{"cursor", "offset", "all"} {
		t.Run(mode, func(t *testing.T) {
			body, res, err := serve(t, Spec{Format: NDJSON}, listPager(listRoute(n, mode)))
			if err != nil || res.Rows != n || res.Truncated {
				t.Fatalf("res %+v err %v", res, err)
			}
			lines := strings.Split(strings.TrimSpace(body), "\n")
			for i, line := range lines {
				if line != `{"i":`+strconv.Itoa(i)+`}` {
					t.Fatalf("line %d = %s", i, line)
				}
			}
		})
	}
}

func TestDecodePageKeepsExactNumbersAndRefusesANonList(t *testing.T) {
	page, err := DecodePage([]byte(`{"items":[{"id":9007199254740993},"x"],"nextCursor":"c","total":2}`))
	if err != nil || page.NextCursor != "c" || *page.Total != 2 {
		t.Fatalf("page %+v err %v", page, err)
	}
	if page.Items[0]["id"] != json.Number("9007199254740993") || page.Items[1]["value"] != "x" {
		t.Fatalf("items %+v", page.Items)
	}
	if _, err := DecodePage([]byte(`{"name":"x"}`)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("not a list: %v", err)
	}
}

func listPager(fetch func(context.Context, string, int) (ListPage, error)) Pager {
	p, _ := ListPager(fetch)
	return p
}

// script serves fixed pages keyed by cursor: each entry is its rows and the
// next cursor.
type scripted map[string]struct {
	n    int
	next string
}

func (sc scripted) pager() Pager {
	return func(_ context.Context, cursor string, _ int) ([]map[string]any, string, error) {
		p := sc[cursor]
		rows := make([]map[string]any, p.n)
		for i := range rows {
			rows[i] = map[string]any{"c": cursor, "i": i}
		}
		return rows, p.next, nil
	}
}

func TestAnEmptyPageWithACursorDoesNotEndTheExport(t *testing.T) {
	_, res, err := serve(t, Spec{Format: NDJSON}, scripted{"": {2, "A"}, "A": {0, "B"}, "B": {0, "C"}, "C": {3, ""}}.pager())
	if err != nil || res.Rows != 5 || res.Outcome(err) != Complete {
		t.Fatalf("res %+v err %v", res, err)
	}
	_, res, err = serve(t, Spec{Format: NDJSON}, scripted{"": {0, "A"}, "A": {4, ""}}.pager())
	if err != nil || res.Rows != 4 {
		t.Fatalf("leading empty page: res %+v err %v", res, err)
	}
}

func TestEndlessEmptyPagesFailRatherThanComplete(t *testing.T) {
	prev := stallAfter
	stallAfter = 300 * time.Millisecond
	t.Cleanup(func() { stallAfter = prev })
	n := 0
	pager := func(context.Context, string, int) ([]map[string]any, string, error) {
		n++
		if n == 1 {
			return []map[string]any{{"n": 1}}, "c0", nil
		}
		return nil, "c" + strconv.Itoa(n), nil
	}
	_, res, err := serve(t, Spec{Format: CSV}, pager)
	if !errors.Is(err, ErrStalled) || res.Outcome(err) != Failed {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestACursorCycleFails(t *testing.T) {
	_, res, err := serve(t, Spec{Format: CSV}, scripted{"": {1, "A"}, "A": {1, "B"}, "B": {1, "A"}}.pager())
	if !errors.Is(err, ErrLoop) || res.Rows != 3 {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestAnOffsetRouteThatIgnoresTheOffsetFails(t *testing.T) {
	total := 3000
	repeat := func(context.Context, string, int) (ListPage, error) {
		items := make([]map[string]any, PageSize)
		for i := range items {
			items[i] = map[string]any{"i": i}
		}
		return ListPage{Items: items, Total: &total}, nil
	}
	_, res, err := serve(t, Spec{Format: CSV}, listPager(repeat))
	if !errors.Is(err, ErrLoop) || res.Rows != PageSize {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestACursorRouteIsNeverPagedByOffset(t *testing.T) {
	total := 10
	calls := 0
	route := func(_ context.Context, cursor string, _ int) (ListPage, error) {
		calls++
		if cursor == "" {
			return ListPage{Items: []map[string]any{{"i": 0}}, NextCursor: "k1", Total: &total}, nil
		}
		return ListPage{Items: []map[string]any{{"i": 1}}, Total: &total}, nil
	}
	_, res, err := serve(t, Spec{Format: CSV}, listPager(route))
	if err != nil || res.Rows != 2 || calls != 2 {
		t.Fatalf("res %+v err %v calls %d", res, err, calls)
	}
}

func TestAFullLastPageAtTheLimitIsNotTruncated(t *testing.T) {
	_, res, err := serve(t, Spec{Format: CSV, MaxRows: 3}, scripted{"": {3, "A"}, "A": {0, ""}}.pager())
	if err != nil || res.Truncated || res.Outcome(err) != Complete {
		t.Fatalf("res %+v err %v", res, err)
	}
	_, res, _ = serve(t, Spec{Format: CSV, MaxRows: 3}, scripted{"": {3, "A"}, "A": {0, "B"}, "B": {1, ""}}.pager())
	if !res.Truncated {
		t.Fatalf("a row past the limit: %+v", res)
	}
}

func TestAFirstPageThatFillsTheCapNamesTheFileOnlyWhenRowsRemain(t *testing.T) {
	for _, c := range []struct {
		pages scripted
		cut   bool
	}{
		{scripted{"": {3, "A"}, "A": {1, ""}}, true},
		{scripted{"": {3, "A"}, "A": {0, "B"}, "B": {2, ""}}, true},
		{scripted{"": {3, "A"}, "A": {0, ""}}, false},
		{scripted{"": {3, ""}}, false},
		{scripted{"": {4, ""}}, true},
	} {
		w := httptest.NewRecorder()
		res, err := Serve(context.Background(), w, Spec{Format: CSV, MaxRows: 3, Name: "orders"}, c.pages.pager())
		named := strings.Contains(w.Header().Get("Content-Disposition"), "orders-truncated-")
		if err != nil || named != c.cut || res.Truncated != c.cut || res.Rows != 3 {
			t.Errorf("%v: named %v truncated %v rows %d err %v", c.pages, named, res.Truncated, res.Rows, err)
		}
	}
}

func TestAnExportOfExactlyTheCapAcrossPagesIsComplete(t *testing.T) {
	w := httptest.NewRecorder()
	res, err := Serve(context.Background(), w, Spec{Format: NDJSON, MaxRows: 5, Name: "orders"}, scripted{"": {3, "A"}, "A": {2, ""}}.pager())
	if err != nil || res.Truncated || res.Rows != 5 || res.Outcome(err) != Complete {
		t.Fatalf("res %+v err %v", res, err)
	}
	if strings.Contains(w.Header().Get("Content-Disposition"), "truncated") || strings.Contains(w.Body.String(), "$export") {
		t.Fatalf("a complete export carries a truncation trailer: %q", w.Body.String())
	}
}

func TestListStateNoticesATotalThatMoved(t *testing.T) {
	totals := []int{3, 2}
	call := 0
	route := func(context.Context, string, int) (ListPage, error) {
		total := totals[call]
		call++
		return ListPage{Items: []map[string]any{{"i": call}}, Total: &total}, nil
	}
	pager, state := ListPager(route)
	_, _, _ = serve(t, Spec{Format: CSV}, pager)
	if !state.TotalChanged {
		t.Fatal("a total that moved went unnoticed")
	}
}

// testdata/formula.json is shared with the web exporter's tests, so both
// guards answer the same.
func TestTheFormulaGuardMatchesTheSharedVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/formula.json")
	if err != nil {
		t.Fatal(err)
	}
	var vec struct{ Formula, Plain []string }
	if err := json.Unmarshal(raw, &vec); err != nil {
		t.Fatal(err)
	}
	for _, s := range vec.Formula {
		if !looksLikeFormula(s) {
			t.Errorf("%q should be guarded", s)
		}
	}
	for _, s := range vec.Plain {
		if looksLikeFormula(s) {
			t.Errorf("%q should stay as is", s)
		}
	}
	if got := string(appendCSVField(nil, "\uFEFF=1", false)); got != "\"'\uFEFF=1\"" {
		t.Errorf("BOM formula → %q", got)
	}
}

func TestWalkReadsPastEmptyPagesAndCountsEveryRow(t *testing.T) {
	var got []string
	n, err := Walk(context.Background(), scripted{"": {0, "A"}, "A": {2, "B"}, "B": {0, "C"}, "C": {1, ""}}.pager(), func(rows []map[string]any) error {
		for _, r := range rows {
			got = append(got, r["c"].(string))
		}
		return nil
	})
	if err != nil || n != 3 || strings.Join(got, "") != "AAC" {
		t.Fatalf("n %d err %v rows %v", n, err, got)
	}
	if _, err := Walk(context.Background(), scripted{"": {1, "A"}, "A": {1, ""}, "B": {1, "A"}}.pager(), func([]map[string]any) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := Walk(context.Background(), scripted{"": {1, "A"}, "A": {1, "A"}}.pager(), func([]map[string]any) error { return nil }); !errors.Is(err, ErrLoop) {
		t.Fatalf("a cursor that repeats: %v", err)
	}
}

func TestAnEmptyPageMayComeAsNull(t *testing.T) {
	page, err := DecodePage([]byte(`{"items":null,"nextCursor":""}`))
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("page %+v err %v", page, err)
	}
	if _, err := DecodePage([]byte(`{"rows":[]}`)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a response without items: %v", err)
	}
}

func TestJSONDocumentCellsKeepTheirExactText(t *testing.T) {
	doc := "{\"big\": 9223372036854775809,\n \"huge\": 1e400, \"n\": null}"
	rows := []map[string]any{
		{"id": 1, "doc": map[string]any{"$json": doc}, "labels": map[string]any{"$json": "x"}},
		{"id": 2, "doc": map[string]any{"$json": "null"}},
		{"id": 3, "doc": nil},
		{"id": 4, "doc": map[string]any{"$json": "{not json"}},
	}
	cols := []string{"id", "doc", "labels"}
	docs := []string{"doc"}

	csv, _, err := serve(t, Spec{Format: CSV, Columns: cols, JSONColumns: docs}, pagesOf(rows))
	if err != nil {
		t.Fatal(err)
	}
	wantCSV := "\uFEFFid,doc,labels\r\n1,\"{\"\"big\"\": 9223372036854775809,\n \"\"huge\"\": 1e400, \"\"n\"\": null}\",\"{\"\"$json\"\":\"\"x\"\"}\"\r\n2,null,\r\n3,,\r\n4,{not json,\r\n"
	if csv != wantCSV {
		t.Fatalf("csv\n got %q\nwant %q", csv, wantCSV)
	}

	nd, _, err := serve(t, Spec{Format: NDJSON, Columns: cols, JSONColumns: docs}, pagesOf(rows))
	if err != nil {
		t.Fatal(err)
	}
	wantND := `{"id":1,"doc":{"big":9223372036854775809,"huge":1e400,"n":null},"labels":{"$json":"x"}}
{"id":2,"doc":null,"labels":null}
{"id":3,"doc":null,"labels":null}
{"id":4,"doc":"{not json","labels":null}
`
	if nd != wantND {
		t.Fatalf("ndjson\n got %q\nwant %q", nd, wantND)
	}
}
