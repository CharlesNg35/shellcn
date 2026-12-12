package mongodb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestMongoDBEditorIntegrity(t *testing.T) {
	if os.Getenv("SHELLCN_MONGODB_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MONGODB_INTEGRATION=1 to run against MongoDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := integrationConfig(ctx, t)
	connectWith := func(readOnly bool) *Session {
		c := map[string]any{}
		for k, v := range cfg {
			c[k] = v
		}
		c["read_only"] = readOnly
		c["require_write_confirmation"] = true
		sess, err := connect(ctx, plugin.ConnectConfig{Config: c, Net: plugintest.DirectTransport()})
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		t.Cleanup(func() { _ = sess.Close() })
		return sess.(*Session)
	}
	s := connectWith(false)
	dbName := fmt.Sprintf("it_integrity_%d", time.Now().UnixNano())
	db := s.client.Database(dbName)
	t.Cleanup(func() { _ = db.Drop(context.Background()) })

	t.Run("aggregate $out is blocked in read-only mode and needs confirmation", func(t *testing.T) {
		if _, err := db.Collection("src").InsertOne(ctx, bson.D{{Key: "a", Value: 1}}); err != nil {
			t.Fatal(err)
		}
		cmd := `{"aggregate":"src","pipeline":[{"$out":"leaked"}],"cursor":{}}`
		for _, ro := range []bool{true, false} {
			sess := connectWith(ro)
			rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, sess, map[string]string{"database": dbName}, nil, nil)
			frame := plugintest.OpenStream(t, rc, commandStream).Request(sqldb.QueryRequest{Query: cmd})
			if ro && !strings.Contains(fmt.Sprint(frame["error"]), "read-only") {
				t.Fatalf("read-only frame = %#v", frame)
			}
			if !ro && frame["requiresConfirmation"] != true {
				t.Fatalf("write-mode frame = %#v", frame)
			}
		}
		names, err := db.ListCollectionNames(ctx, bson.D{{Key: "name", Value: "leaked"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(names) != 0 {
			t.Fatal("$out wrote a collection without confirmation")
		}
	})

	t.Run("a find that leaves a cursor open reports truncation", func(t *testing.T) {
		docs := make([]any, 150)
		for i := range docs {
			docs[i] = bson.D{{Key: "n", Value: i}}
		}
		if _, err := db.Collection("many").InsertMany(ctx, docs); err != nil {
			t.Fatal(err)
		}
		res, err := executeCommandRequest(ctx, s, dbName, sqldb.QueryRequest{Query: `{"find":"many"}`, RequestID: "r1"})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Truncated || res.RowLimit != len(res.Rows) || len(res.Rows) >= 150 || res.RequestID != "r1" {
			t.Fatalf("result truncated=%v limit=%d rows=%d id=%q", res.Truncated, res.RowLimit, len(res.Rows), res.RequestID)
		}
		res, err = executeCommandRequest(ctx, s, dbName, sqldb.QueryRequest{Query: `{"find":"many","limit":5}`})
		if err != nil {
			t.Fatal(err)
		}
		if res.Truncated || len(res.Rows) != 5 {
			t.Fatalf("limited find truncated=%v rows=%d", res.Truncated, len(res.Rows))
		}
	})

	t.Run("saving the editor text unchanged keeps every BSON type", func(t *testing.T) {
		dec, _ := bson.ParseDecimal128("12345678901234567890.0123456789")
		original := bson.D{
			{Key: "_id", Value: int32(1)},
			{Key: "big", Value: int64(9007199254740993)},
			{Key: "small", Value: int64(7)},
			{Key: "ratio", Value: 5.0},
			{Key: "count", Value: int32(3)},
			{Key: "price", Value: dec},
			{Key: "at", Value: bson.NewDateTimeFromTime(time.Date(2026, 3, 29, 1, 30, 0, 0, time.UTC))},
			{Key: "ref", Value: bson.NewObjectID()},
			{Key: "label", Value: "before"},
		}
		coll := db.Collection("docs")
		if _, err := coll.InsertOne(ctx, original); err != nil {
			t.Fatal(err)
		}
		id, err := encodeDocumentID(dbName, "docs", int32(1))
		if err != nil {
			t.Fatal(err)
		}
		params := map[string]string{"id": id}
		source, err := readDocumentSource(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		edited := strings.Replace(source.(string), `"before"`, `"after"`, 1)
		save := func(original string, force bool) error {
			body, _ := json.Marshal(map[string]any{"content": edited, "original": original, "force": force})
			_, err := updateDocument(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, body))
			return err
		}
		if err := save(source.(string), false); err != nil {
			t.Fatalf("save: %v", err)
		}
		var stored bson.Raw
		if err := coll.FindOne(ctx, bson.D{{Key: "_id", Value: int32(1)}}).Decode(&stored); err != nil {
			t.Fatal(err)
		}
		want := map[string]bson.Type{
			"big": bson.TypeInt64, "small": bson.TypeInt64, "ratio": bson.TypeDouble, "count": bson.TypeInt32,
			"price": bson.TypeDecimal128, "at": bson.TypeDateTime, "ref": bson.TypeObjectID,
		}
		for key, typ := range want {
			if got := stored.Lookup(key).Type; got != typ {
				t.Errorf("%s stored as %v, want %v", key, got, typ)
			}
		}
		if got := stored.Lookup("big").Int64(); got != 9007199254740993 {
			t.Errorf("big = %d", got)
		}
		if got := stored.Lookup("label").StringValue(); got != "after" {
			t.Errorf("label = %q", got)
		}
		elems, _ := stored.Elements()
		if elems[1].Key() != "big" || elems[len(elems)-1].Key() != "label" {
			t.Errorf("field order changed: %v", stored)
		}

		if err := save(source.(string), false); !errors.Is(err, plugin.ErrConflict) {
			t.Fatalf("saving over a changed document: err = %v, want conflict", err)
		}
		if err := save(source.(string), true); err != nil {
			t.Fatalf("forced save: %v", err)
		}
	})

	t.Run("concurrent field additions and type changes are conflicts", func(t *testing.T) {
		coll := db.Collection("concurrent")
		load := func(id int32, doc bson.D) (string, map[string]string) {
			t.Helper()
			if _, err := coll.InsertOne(ctx, append(bson.D{{Key: "_id", Value: id}}, doc...)); err != nil {
				t.Fatal(err)
			}
			encoded, err := encodeDocumentID(dbName, "concurrent", id)
			if err != nil {
				t.Fatal(err)
			}
			params := map[string]string{"id": encoded}
			source, err := readDocumentSource(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, nil))
			if err != nil {
				t.Fatal(err)
			}
			return source.(string), params
		}
		save := func(params map[string]string, content, original string) error {
			body, _ := json.Marshal(map[string]any{"content": content, "original": original})
			_, err := updateDocument(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, body))
			return err
		}

		added, params := load(1, bson.D{{Key: "a", Value: int32(1)}})
		if _, err := coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: int32(1)}}, bson.D{{Key: "$set", Value: bson.D{{Key: "c", Value: int32(2)}}}}); err != nil {
			t.Fatal(err)
		}
		if err := save(params, strings.Replace(added, `"a": 1`, `"a": 5`, 1), added); !errors.Is(err, plugin.ErrConflict) {
			t.Fatalf("save over an added field: err = %v, want conflict", err)
		}
		var kept bson.M
		if err := coll.FindOne(ctx, bson.D{{Key: "_id", Value: int32(1)}}).Decode(&kept); err != nil || kept["c"] != int32(2) {
			t.Fatalf("the concurrently added field was lost: %v %v", kept, err)
		}

		retyped, params := load(2, bson.D{{Key: "n", Value: int32(1)}})
		if _, err := coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: int32(2)}}, bson.D{{Key: "$set", Value: bson.D{{Key: "n", Value: 1.0}}}}); err != nil {
			t.Fatal(err)
		}
		if err := save(params, retyped, retyped); !errors.Is(err, plugin.ErrConflict) {
			t.Fatalf("save over a type change: err = %v, want conflict", err)
		}

		dollar, params := load(3, bson.D{{Key: "path", Value: "$where"}})
		if err := save(params, strings.Replace(dollar, `"$where"`, `"$other"`, 1), dollar); err != nil {
			t.Fatalf("a string value starting with $ must compare literally: %v", err)
		}
		if err := save(params, dollar, `{"$where": "true"}`); !errors.Is(err, plugin.ErrConflict) {
			t.Fatalf("an operator in the original must compare as data: err = %v, want conflict", err)
		}

		priced, params := load(4, bson.D{{Key: "$price", Value: int32(1)}})
		if err := save(params, strings.Replace(priced, `"$price": 1`, `"$price": 2`, 1), priced); err != nil {
			t.Fatalf("a $-prefixed field name must save without force: %v", err)
		}
		var stored bson.M
		if err := coll.FindOne(ctx, bson.D{{Key: "_id", Value: int32(4)}}).Decode(&stored); err != nil || stored["$price"] != int32(2) {
			t.Fatalf("stored = %v %v", stored, err)
		}
	})
}
