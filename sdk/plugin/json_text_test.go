package plugin

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

const exactDoc = `{ "big": 9223372036854775809, "huge": 1e400, "dup": 1, "dup": 2,
  "n": null, "list": [null, {"x": null}] }`

func TestJSONTextSurvivesAJSONRoundTrip(t *testing.T) {
	raw, err := json.Marshal(map[string]any{"doc": JSONText(exactDoc), "sqlNull": nil})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	text, ok := AsJSONText(decoded["doc"])
	if !ok || text != exactDoc {
		t.Fatalf("decoded doc = %#v", decoded["doc"])
	}
	if _, ok := AsJSONText(decoded["sqlNull"]); ok {
		t.Fatal("SQL NULL read as a JSON document")
	}
}

func TestAsJSONTextOnlyTakesTheMarker(t *testing.T) {
	cases := map[string]struct {
		v    any
		want bool
	}{
		"typed":         {JSONText("null"), true},
		"wire":          {map[string]any{"$json": "[]"}, true},
		"string map":    {map[string]string{"$json": "1"}, true},
		"extra key":     {map[string]any{"$json": "1", "x": 1}, false},
		"not text":      {map[string]any{"$json": 1}, false},
		"plain object":  {map[string]any{"json": "1"}, false},
		"plain string":  {"{}", false},
		"raw json null": {nil, false},
	}
	for name, c := range cases {
		if _, got := AsJSONText(c.v); got != c.want {
			t.Errorf("%s: AsJSONText = %v, want %v", name, got, c.want)
		}
	}
}

func TestCompactJSONTextKeepsNumbersAndKeys(t *testing.T) {
	got, ok := CompactJSONText(exactDoc)
	want := `{"big":9223372036854775809,"huge":1e400,"dup":1,"dup":2,"n":null,"list":[null,{"x":null}]}`
	if !ok || string(got) != want {
		t.Fatalf("compact = %s, %v", got, ok)
	}
	if _, ok := CompactJSONText("{nope"); ok {
		t.Fatal("invalid JSON compacted")
	}
}

func TestCompareCellsOrdersJSONTextAsText(t *testing.T) {
	if CompareCells(JSONText(`{"a":1}`), JSONText(`{"b":1}`)) >= 0 {
		t.Fatal("JSON documents do not sort by their text")
	}
	if CompareCells(nil, JSONText("null")) >= 0 {
		t.Fatal("SQL NULL must sort before a JSON null")
	}
}

func TestOnlyTypedJSONTextSortsAsItsDocument(t *testing.T) {
	doc := JSONText(`{"a": 1}`)
	if CompareCells(doc, JSONText(`{"a":0}`)) >= 0 {
		t.Fatal(`documents sort by their text as stored: {"a": 1} before {"a":0}`)
	}
	labels := map[string]any{JSONTextKey: "a"}
	if CompareCells(labels, "b") <= 0 {
		t.Fatalf("a label map shaped like a document cell must sort as its own text, not as %q", "a")
	}
}

func TestDocumentScalarsSortAsText(t *testing.T) {
	cells := []any{JSONText("9"), JSONText(`{"a": 1}`), nil, JSONText("100"), JSONText(`"Abc"`), JSONText("true"), JSONText("10"), JSONText("null")}
	slices.SortStableFunc(cells, CompareCells)
	got := fmt.Sprint(cells)
	if want := `[<nil> "Abc" 10 100 9 null true {"a": 1}]`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
