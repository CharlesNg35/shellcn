package mongodb

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestEditableExtJSONRoundTripPreservesTypesAndOrder(t *testing.T) {
	dec, err := bson.ParseDecimal128("12345678901234567890.0123456789")
	if err != nil {
		t.Fatal(err)
	}
	oid, _ := bson.ObjectIDFromHex("64b7f0c2a1b2c3d4e5f60718")
	original := bson.D{
		{Key: "_id", Value: int32(1)},
		{Key: "zeta", Value: "first key stays first"},
		{Key: "big", Value: int64(9007199254740993)},
		{Key: "small", Value: int64(7)},
		{Key: "ratio", Value: 5.0},
		{Key: "count", Value: int32(3)},
		{Key: "price", Value: dec},
		{Key: "at", Value: bson.NewDateTimeFromTime(time.Date(2026, 3, 29, 1, 30, 0, 0, time.UTC))},
		{Key: "ref", Value: oid},
		{Key: "uid", Value: bson.Binary{Subtype: 4, Data: []byte{0xa0, 0xee, 0xbc, 0x99, 0x9c, 0x0b, 0x4e, 0xf8, 0xbb, 0x6d, 0x6b, 0xb9, 0xbd, 0x38, 0x0a, 0x11}}},
		{Key: "flag", Value: nil},
		{Key: "inf", Value: bson.D{{Key: "x", Value: -1.5}}},
		{Key: "nested", Value: bson.A{int32(1), int64(2), bson.D{{Key: "deep", Value: 1.5}}}},
	}
	text, err := editableExtJSON(original)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"$numberLong": "9007199254740993"`, `"$numberLong": "7"`, `"ratio": 5.0`, `"count": 3`, `"$numberDecimal"`, `"$date": "2026-03-29T01:30:00Z"`, `"$oid"`} {
		if !strings.Contains(text, want) {
			t.Errorf("editable text lacks %s:\n%s", want, text)
		}
	}
	back, err := parseDocument(text)
	if err != nil {
		t.Fatal(err)
	}
	wantRaw, _ := bson.Marshal(original)
	gotRaw, _ := bson.Marshal(back)
	if string(wantRaw) != string(gotRaw) {
		t.Fatalf("round trip changed the document:\nwant %v\n got %v", bson.Raw(wantRaw), bson.Raw(gotRaw))
	}
}

func TestDisplayDocumentKeepsBigIntegersExact(t *testing.T) {
	doc, err := displayDocument(bson.D{{Key: "big", Value: int64(9007199254740993)}, {Key: "n", Value: int64(5)}, {Key: "f", Value: 2.5}})
	if err != nil {
		t.Fatal(err)
	}
	if doc["big"] != "9007199254740993" || doc["n"] != int64(5) || doc["f"] != 2.5 {
		t.Fatalf("display document = %#v", doc)
	}
}

func TestPipelineWritesDetectsOutAndMergeInDecodedStages(t *testing.T) {
	for _, raw := range []string{
		`{"aggregate":"c","pipeline":[{"$out":"x"}],"cursor":{}}`,
		`{"aggregate":"c","pipeline":[{"$match":{}},{"$merge":{"into":"x"}}],"cursor":{}}`,
	} {
		command, err := parseDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		if isReadOnlyCommand(command) {
			t.Fatalf("%s classified read-only", raw)
		}
	}
	command, _ := parseDocument(`{"aggregate":"c","pipeline":[{"$match":{"$out":1}}],"cursor":{}}`)
	if !isReadOnlyCommand(command) {
		t.Fatal("a $match on a field named $out is not a write stage")
	}
}

func TestCommandNameKeepsTheUsersFirstKey(t *testing.T) {
	command, err := parseDocument(`{"createIndexes":"c","indexes":[{"key":{"a":1},"name":"a_1"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if got := commandName(command); got != "createIndexes" {
			t.Fatalf("command name = %q", got)
		}
	}
	if isReadOnlyCommand(command) {
		t.Fatal("createIndexes is a write")
	}
}

func TestCreateBodyKeepsBigIntegersAndExtendedJSON(t *testing.T) {
	for name, body := range map[string]string{
		"inline object": `{"n": 9007199254740993, "at": {"$date": "2026-01-02T03:04:05Z"}}`,
		"text":          `"{\"n\": 9007199254740993, \"at\": {\"$date\": \"2026-01-02T03:04:05Z\"}}"`,
	} {
		text, err := documentText(json.RawMessage(body))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		doc, err := parseDocument(text)
		if err != nil {
			t.Fatalf("%s: parse: %v", name, err)
		}
		if got := lookup(doc, "n"); got != int64(9007199254740993) {
			t.Errorf("%s: n = %#v, want int64 9007199254740993", name, got)
		}
		if _, ok := lookup(doc, "at").(bson.DateTime); !ok {
			t.Errorf("%s: at = %#v, want a BSON date", name, lookup(doc, "at"))
		}
	}
	for _, body := range []string{``, `null`, `""`} {
		if _, err := documentText(json.RawMessage(body)); err == nil {
			t.Errorf("document %q must be refused", body)
		}
	}
}
