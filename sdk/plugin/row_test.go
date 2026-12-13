package plugin

import (
	"encoding/json"
	"testing"
)

func TestRowEnvelopeNeverCollidesWithDataFields(t *testing.T) {
	row := TableRow{
		"ref":    "user ref",
		"_key":   "user key",
		"_links": "user links",
		"_id":    "user id",
		RowRef:   ResourceIdentity{Kind: "doc", Name: "d1", UID: "d1"},
		RowKey:   map[string]any{"_id": "d1"},
	}
	for _, k := range []string{"ref", "_key", "_links", "_id"} {
		if IsRowMeta(k) {
			t.Fatalf("%q is a data field, not envelope", k)
		}
	}
	for _, k := range []string{RowRef, RowKey, RowLinks} {
		if !IsRowMeta(k) {
			t.Fatalf("%q must be envelope", k)
		}
	}
	if ref, ok := RefOf(row); !ok || ref.UID != "d1" {
		t.Fatalf("RefOf = %+v %v", ref, ok)
	}

	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back["ref"] != "user ref" || back["_key"] != "user key" {
		t.Fatalf("data fields lost in JSON: %s", raw)
	}
	if _, ok := back[RowRef].(map[string]any); !ok {
		t.Fatalf("envelope ref lost in JSON: %s", raw)
	}

	if got := FilterRows([]TableRow{row}, "user key"); len(got) != 1 {
		t.Fatal("data field named _key must be searchable")
	}
	if got := FilterRows([]TableRow{row}, "d1"); len(got) != 0 {
		t.Fatal("envelope values must not match search")
	}
	if RecordField(RowKey) != "${record.\x00key}" {
		t.Fatalf("RecordField = %q", RecordField(RowKey))
	}
}

func TestDecimalFieldKeepsExactText(t *testing.T) {
	schema := Schema{Groups: []Group{{Name: "Main", Fields: []Field{
		{Key: "id", Label: "ID", Type: FieldDecimal},
	}}}}
	for _, ok := range []any{"9007199254740993", "-12.500", "1e30", float64(4), json.Number("12345678901234567890")} {
		if err := schema.ValidateValues(map[string]any{"id": ok}, nil); err != nil {
			t.Fatalf("%v rejected: %v", ok, err)
		}
	}
	for _, bad := range []any{"12abc", "1.2.3", "1 2", true} {
		if err := schema.ValidateValues(map[string]any{"id": bad}, nil); err == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
}
