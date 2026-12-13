package mongodb

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func extJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := bson.MarshalExtJSON(v, true, false)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTranslateShellStatements(t *testing.T) {
	cases := []struct {
		in    string
		want  bson.D
		admin bool
	}{
		{`db.customers.find({ status: "active" })`, bson.D{{Key: "find", Value: "customers"}, {Key: "filter", Value: bson.D{{Key: "status", Value: "active"}}}, {Key: "limit", Value: int32(50)}}, false},
		{"db.customers.find({}, {name: 1, _id: 0}).sort({name: -1}).skip(10).limit(5)", bson.D{{Key: "find", Value: "customers"}, {Key: "filter", Value: bson.D{}}, {Key: "projection", Value: bson.D{{Key: "name", Value: float64(1)}, {Key: "_id", Value: float64(0)}}}, {Key: "sort", Value: bson.D{{Key: "name", Value: float64(-1)}}}, {Key: "skip", Value: int64(10)}, {Key: "limit", Value: int64(5)}}, false},
		{`db["odd name"].findOne({_id: 1})`, bson.D{{Key: "find", Value: "odd name"}, {Key: "filter", Value: bson.D{{Key: "_id", Value: float64(1)}}}, {Key: "limit", Value: int32(1)}, {Key: "singleBatch", Value: true}}, false},
		{`db.getCollection("a.b").countDocuments({x: {$gt: 2}})`, bson.D{{Key: "count", Value: "a.b"}, {Key: "query", Value: bson.D{{Key: "x", Value: bson.D{{Key: "$gt", Value: float64(2)}}}}}}, false},
		{"db.system.users.estimatedDocumentCount()", bson.D{{Key: "count", Value: "system.users"}}, false},
		{`db.c.aggregate([{ $match: {a: 1} }, {$out: "x"}], {allowDiskUse: true})`, bson.D{{Key: "aggregate", Value: "c"}, {Key: "pipeline", Value: bson.A{bson.D{{Key: "$match", Value: bson.D{{Key: "a", Value: float64(1)}}}}, bson.D{{Key: "$out", Value: "x"}}}}, {Key: "allowDiskUse", Value: true}, {Key: "cursor", Value: bson.D{}}}, false},
		{`db.c.distinct("city", {active: true})`, bson.D{{Key: "distinct", Value: "c"}, {Key: "key", Value: "city"}, {Key: "query", Value: bson.D{{Key: "active", Value: true}}}}, false},
		{`db.c.insertOne({a: 'x',})`, bson.D{{Key: "insert", Value: "c"}, {Key: "documents", Value: bson.A{bson.D{{Key: "a", Value: "x"}}}}}, false},
		{`db.c.insertMany([{a: 1}, {a: 2}])`, bson.D{{Key: "insert", Value: "c"}, {Key: "documents", Value: bson.A{bson.D{{Key: "a", Value: float64(1)}}, bson.D{{Key: "a", Value: float64(2)}}}}}, false},
		{`db.c.updateMany({a: 1}, {$set: {b: 2}}, {upsert: true})`, bson.D{{Key: "update", Value: "c"}, {Key: "updates", Value: bson.A{bson.D{{Key: "q", Value: bson.D{{Key: "a", Value: float64(1)}}}, {Key: "u", Value: bson.D{{Key: "$set", Value: bson.D{{Key: "b", Value: float64(2)}}}}}, {Key: "multi", Value: true}, {Key: "upsert", Value: true}}}}}, false},
		{`db.c.replaceOne({_id: 1}, {a: 2})`, bson.D{{Key: "update", Value: "c"}, {Key: "updates", Value: bson.A{bson.D{{Key: "q", Value: bson.D{{Key: "_id", Value: float64(1)}}}, {Key: "u", Value: bson.D{{Key: "a", Value: float64(2)}}}, {Key: "multi", Value: false}}}}}, false},
		{`db.c.deleteOne({a: 1})`, bson.D{{Key: "delete", Value: "c"}, {Key: "deletes", Value: bson.A{bson.D{{Key: "q", Value: bson.D{{Key: "a", Value: float64(1)}}}, {Key: "limit", Value: int32(1)}}}}}, false},
		{`db.c.deleteMany({})`, bson.D{{Key: "delete", Value: "c"}, {Key: "deletes", Value: bson.A{bson.D{{Key: "q", Value: bson.D{}}, {Key: "limit", Value: int32(0)}}}}}, false},
		{`db.c.createIndex({a: 1, b: -1}, {unique: true})`, bson.D{{Key: "createIndexes", Value: "c"}, {Key: "indexes", Value: bson.A{bson.D{{Key: "key", Value: bson.D{{Key: "a", Value: float64(1)}, {Key: "b", Value: float64(-1)}}}, {Key: "unique", Value: true}, {Key: "name", Value: "a_1_b_-1"}}}}}, false},
		{`db.c.dropIndex("a_1")`, bson.D{{Key: "dropIndexes", Value: "c"}, {Key: "index", Value: "a_1"}}, false},
		{"db.c.drop()", bson.D{{Key: "drop", Value: "c"}}, false},
		{"db.c.getIndexes()", bson.D{{Key: "listIndexes", Value: "c"}}, false},
		{"db.runCommand({ ping: 1 })", bson.D{{Key: "ping", Value: float64(1)}}, false},
		{"db.getCollectionNames()", bson.D{{Key: "listCollections", Value: int32(1)}, {Key: "nameOnly", Value: true}}, false},
		{"db.stats();", bson.D{{Key: "dbStats", Value: int32(1)}}, false},
		{"show collections", bson.D{{Key: "listCollections", Value: int32(1)}, {Key: "nameOnly", Value: true}}, false},
		{"show dbs", bson.D{{Key: "listDatabases", Value: int32(1)}}, true},
		{`{"find": "c", "filter": {"_id": {"$oid": "65a1b2c3d4e5f60718293a4b"}}}`, bson.D{{Key: "find", Value: "c"}, {Key: "filter", Value: bson.D{{Key: "_id", Value: mustOID(t, "65a1b2c3d4e5f60718293a4b")}}}}, false},
	}
	for _, c := range cases {
		got, err := translateShell(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if extJSON(t, got.command) != extJSON(t, c.want) || got.admin != c.admin {
			t.Fatalf("%s:\n got %s admin=%v\nwant %s", c.in, extJSON(t, got.command), got.admin, extJSON(t, c.want))
		}
	}
}

func mustOID(t *testing.T, hex string) bson.ObjectID {
	t.Helper()
	id, err := bson.ObjectIDFromHex(hex)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestShellLiteralConstructors(t *testing.T) {
	got, err := translateShell(`db.c.find({
		// a comment
		id: ObjectId("65a1b2c3d4e5f60718293a4b"), /* another */
		at: ISODate("2024-03-01T10:00:00Z"), day: new Date("2024-03-02"),
		big: NumberLong("9007199254740993"), small: NumberInt(7), long: NumberLong(5), int: NumberInt(-4), price: NumberDecimal("12.50"),
		ref: UUID("0e3b2c4a-1f6d-4c8e-9a7b-2d5f6e8a9b0c"), name: /^ad[a-z]+$/mi,
		f: 1.5, neg: -3, e: 2e3, big64: 3000000000, inf: -Infinity, "quoted key": 'it\'s', nested: [1, [2], {x: null}],
	})`)
	if err != nil {
		t.Fatal(err)
	}
	filter := lookup(got.command, "filter").(bson.D)
	want := map[string]any{
		"id":         mustOID(t, "65a1b2c3d4e5f60718293a4b"),
		"at":         bson.NewDateTimeFromTime(time.Date(2024, 3, 1, 10, 0, 0, 0, time.UTC)),
		"day":        bson.NewDateTimeFromTime(time.Date(2024, 3, 2, 0, 0, 0, 0, time.UTC)),
		"big":        int64(9007199254740993),
		"long":       int64(5),
		"int":        int32(-4),
		"small":      int32(7),
		"name":       bson.Regex{Pattern: "^ad[a-z]+$", Options: "im"},
		"f":          1.5,
		"neg":        -3.0,
		"e":          2000.0,
		"big64":      3e9,
		"inf":        math.Inf(-1),
		"quoted key": "it's",
	}
	for key, w := range want {
		if v := lookup(filter, key); v != w {
			t.Fatalf("%s = %#v, want %#v", key, v, w)
		}
	}
	if d, ok := lookup(filter, "price").(bson.Decimal128); !ok || d.String() != "12.50" {
		t.Fatalf("price = %#v", lookup(filter, "price"))
	}
	if b, ok := lookup(filter, "ref").(bson.Binary); !ok || b.Subtype != bson.TypeBinaryUUID || len(b.Data) != 16 {
		t.Fatalf("ref = %#v", lookup(filter, "ref"))
	}
}

func TestShellRejectsCodeWithAPosition(t *testing.T) {
	cases := []struct {
		in, at, msg string
	}{
		{`db.c.find({ a: someVar })`, "someVar", "not a literal"},
		{`db.c.find({ a: function() {} })`, "function", "is not supported"},
		{`db.c.find({ a: 1 + 2 })`, "+", "',' or '}'"},
		{`db.c.find({ a: ObjectId("nope") })`, `ObjectId("nope")`, "24-character hex"},
		{`db.c.frobnicate()`, "frobnicate", "not supported"},
		{`db.c.find({}).explain()`, "explain", "not supported"},
		{`db.c.find({ a: "open })`, `"open })`, "unterminated string"},
		{`drop database`, "drop", "expected db or show"},
		{`db.c.find({}) extra`, "extra", "unexpected text"},
		{`show users`, "users", "show supports"},
		{`db.c.updateOne({a: 1}, {$set: {b: 2}}, {multi: true})`, "{multi", `cannot set "multi"`},
		{`db.c.deleteMany({}, {limit: 1})`, "{limit", `cannot set "limit"`},
		{`db.c.aggregate([], {pipeline: []})`, "{pipeline", `cannot set "pipeline"`},
	}
	for _, c := range cases {
		_, err := translateShell(c.in)
		var se *shellError
		if !errors.As(err, &se) || !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("%s: err = %v", c.in, err)
		}
		if !strings.Contains(se.msg, c.msg) {
			t.Fatalf("%s: message %q lacks %q", c.in, se.msg, c.msg)
		}
		if got := c.in[se.offset:]; !strings.HasPrefix(got, c.at) {
			t.Fatalf("%s: error points at %q, want %q", c.in, got, c.at)
		}
	}
}

func TestSplitShellStatements(t *testing.T) {
	src := "db.a.find({x: 1})\n  .sort({x: 1})\n  .limit(2)\n\n// only a comment\ndb.b.find({s: \"a;b\\n\"}); db.c.find({r: /x;y/})\nshow dbs"
	spans := splitShell(src)
	want := []string{"db.a.find({x: 1})\n  .sort({x: 1})\n  .limit(2)", "// only a comment\ndb.b.find({s: \"a;b\\n\"})", "db.c.find({r: /x;y/})", "show dbs"}
	if len(spans) != len(want) {
		t.Fatalf("spans = %#v", spans)
	}
	for i, sp := range spans {
		if sp.Text != want[i] || src[sp.Start:sp.End] != sp.Text {
			t.Fatalf("span %d = %#v, want %q", i, sp, want[i])
		}
	}
	multi := "db.c.find({\n  a: 1,\n  b: 2\n})"
	if spans := splitShell(multi); len(spans) != 1 {
		t.Fatalf("multi-line document split: %#v", spans)
	}
}

func TestConsoleRunsOnlyTheStatementAtTheCursorAndChecksAllFirst(t *testing.T) {
	ro := &Session{opts: optionsData{ReadOnly: true}}
	src := "db.c.find({})\ndb.c.deleteMany({})"
	cursor := utf16Len(src[:strings.Index(src, "delete")])
	_, err := executeCommandRequest(context.Background(), ro, "test", sqldb.QueryRequest{Query: src, Cursor: &cursor})
	var ce *consoleError
	if !errors.Is(err, plugin.ErrForbidden) || !errors.As(err, &ce) || ce.span.Text != "db.c.deleteMany({})" || ce.index != 0 {
		t.Fatalf("err = %#v", err)
	}
	// Without a cursor every statement is checked before the first one runs.
	_, err = executeCommandRequest(context.Background(), ro, "test", sqldb.QueryRequest{Query: src})
	if !errors.Is(err, plugin.ErrForbidden) || !errors.As(err, &ce) || ce.index != 1 {
		t.Fatalf("err = %v", err)
	}
	_, err = executeCommandRequest(context.Background(), ro, "test", sqldb.QueryRequest{Query: `db.c.aggregate([{$out: "leak"}])`})
	if !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("$out aggregate in read-only mode: %v", err)
	}
	_, err = executeCommandRequest(context.Background(), &Session{opts: optionsData{RequireConfirm: true}}, "test", sqldb.QueryRequest{Query: `db.c.aggregate([{$merge: {into: "x"}}])`})
	var confirmErr confirmationError
	if !errors.As(err, &confirmErr) {
		t.Fatalf("$merge aggregate needs confirmation: %v", err)
	}
}

func TestErrorPayloadPointsAtTheFailingInput(t *testing.T) {
	src := "db.c.find({})\n😀; db.c.find({ a: oops })"
	_, err := executeCommandRequest(context.Background(), &Session{}, "test", sqldb.QueryRequest{Query: src, RequestID: "r"})
	payload := errorPayload(sqldb.QueryRequest{Query: src, RequestID: "r"}, err)
	// "😀" is the second statement and fails first.
	if payload["statementIndex"] != 1 {
		t.Fatalf("payload = %#v", payload)
	}
	stmt := payload["statementRange"].(*sqldb.TextRange)
	if stmt.From != utf16Len(src[:strings.Index(src, "😀")]) {
		t.Fatalf("statementRange = %#v", stmt)
	}
	src = "db.c.find({})\ndb.c.find({ a: oops })"
	_, err = executeCommandRequest(context.Background(), &Session{opts: optionsData{ReadOnly: true}}, "test", sqldb.QueryRequest{Query: src})
	payload = errorPayload(sqldb.QueryRequest{Query: src}, err)
	er := payload["errorRange"].(*sqldb.TextRange)
	at := strings.Index(src, "oops")
	if er.From != at || er.To != at+4 || payload["statementIndex"] != 1 {
		t.Fatalf("errorRange = %#v payload=%#v", er, payload)
	}
	if strings.HasPrefix(payload["error"].(string), "invalid input") {
		t.Fatalf("error keeps the sentinel prefix: %q", payload["error"])
	}
}

func TestCollectionRefQuotesOddNames(t *testing.T) {
	if collectionRef("users") != "db.users" || collectionRef("system.views") != "db.system.views" || collectionRef("my coll") != `db["my coll"]` {
		t.Fatalf("refs: %s %s %s", collectionRef("users"), collectionRef("system.views"), collectionRef("my coll"))
	}
}
