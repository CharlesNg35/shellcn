package mongodb

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestMongoDBShellConsoleIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_MONGODB_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MONGODB_INTEGRATION=1 to run against MongoDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := integrationConfig(ctx, t)
	cfg["require_write_confirmation"] = true
	sess, err := connect(ctx, plugin.ConnectConfig{Config: cfg, Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	s := sess.(*Session)
	dbName := fmt.Sprintf("it_shell_%d", time.Now().UnixNano())
	t.Cleanup(func() { _ = s.client.Database(dbName).Drop(context.Background()) })
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, map[string]string{"database": dbName}, nil, nil)
	stream := plugintest.OpenStream(t, rc, commandStream)

	insert := `db.people.insertMany([{ name: "Ada", age: NumberInt(36) }, { name: "Linus", age: 54 }, { name: "Grace", age: 85 }])`
	if frame := stream.Request(sqldb.QueryRequest{Query: insert}); frame["requiresConfirmation"] != true {
		t.Fatalf("write without confirmation: %#v", frame)
	}
	frame := stream.Request(sqldb.QueryRequest{Query: insert, Confirm: true})
	if frame["error"] != nil || frame["commandTag"] != "insert 3" {
		t.Fatalf("insert frame = %#v", frame)
	}

	script := "db.people.find({ age: { $gt: 40 } })\n  .sort({ age: -1 })\n  .limit(1)\ndb.people.distinct(\"name\")"
	frame = stream.Request(sqldb.QueryRequest{Query: script})
	statements, _ := frame["statements"].([]any)
	if frame["error"] != nil || len(statements) != 2 {
		t.Fatalf("script frame = %#v", frame)
	}
	first := statements[0].(map[string]any)
	if rows := first["rows"].([]any); len(rows) != 1 || !strings.Contains(fmt.Sprint(rows[0]), "Grace") {
		t.Fatalf("sorted find rows = %#v", first["rows"])
	}
	if r := first["range"].(map[string]any); r["from"] != float64(0) {
		t.Fatalf("first range = %#v", r)
	}
	if rows := statements[1].(map[string]any)["rows"].([]any); len(rows) != 3 {
		t.Fatalf("distinct rows = %#v", rows)
	}

	cursor := len("db.people.find({})\nd")
	frame = stream.Request(sqldb.QueryRequest{Query: "db.people.find({})\ndb.people.countDocuments({ age: { $lt: 60 } })", Cursor: &cursor})
	if frame["error"] != nil || frame["commandTag"] != "count 2" {
		t.Fatalf("cursor frame = %#v", frame)
	}

	frame = stream.Request(sqldb.QueryRequest{Query: "show dbs"})
	if frame["error"] != nil || !strings.Contains(fmt.Sprint(frame["rows"]), dbName) {
		t.Fatalf("show dbs frame = %#v", frame)
	}

	frame = stream.Request(sqldb.QueryRequest{Query: "db.people.find({ name: nope })"})
	if frame["errorRange"] == nil || strings.HasPrefix(fmt.Sprint(frame["error"]), "invalid input") {
		t.Fatalf("error frame = %#v", frame)
	}
}
