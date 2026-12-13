package export

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/time/rate"
)

func init() { pagePace = rate.Inf }

func serve(t *testing.T, spec Spec, pager Pager) (string, Result, error) {
	t.Helper()
	w := httptest.NewRecorder()
	res, err := Serve(context.Background(), w, spec, pager)
	return w.Body.String(), res, err
}

func pages(all ...[]map[string]any) Pager {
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
	body, res, err := serve(t, Spec{Format: CSV, Columns: []string{"a", "b", "c", "d", "e", "f"}}, pages(rows))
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
	body, _, _ := serve(t, Spec{Format: NDJSON}, pages(rows))
	if body != "{\"a\":2,\"b\":1}\n" {
		t.Fatalf("ndjson %q", body)
	}
}

func TestJSONIsOneArrayInColumnOrder(t *testing.T) {
	body, _, _ := serve(t, Spec{Format: JSON, Columns: []string{"z", "a"}},
		pages([]map[string]any{{"a": 1, "z": "x"}}, []map[string]any{{"a": 2}}))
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
	body, res, err := serve(t, Spec{Format: NDJSON, MaxRows: 4}, pages(page, page))
	if err != nil || res.Rows != 4 || !res.Truncated || res.Outcome(err) != Truncated {
		t.Fatalf("res %+v err %v", res, err)
	}
	if strings.Count(body, "\n") != 4 {
		t.Fatalf("body %q", body)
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
			body, res, err := serve(t, Spec{Format: NDJSON}, ListPager(listRoute(n, mode)))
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
