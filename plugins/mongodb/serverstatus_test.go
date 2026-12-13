package mongodb

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// serverStatus as the driver hands it over: decoded into bson.M, whose nested
// documents come back as bson.D.
func decodedServerStatus(t *testing.T) bson.M {
	t.Helper()
	raw, err := bson.Marshal(bson.D{
		{Key: "host", Value: "db1"},
		{Key: "uptime", Value: 120.0},
		{Key: "repl", Value: bson.D{{Key: "setName", Value: "rs0"}, {Key: "stateStr", Value: "PRIMARY"}}},
		{Key: "connections", Value: bson.D{{Key: "current", Value: int32(9)}, {Key: "available", Value: int32(1)}}},
		{Key: "network", Value: bson.D{{Key: "bytesIn", Value: int64(10)}, {Key: "bytesOut", Value: int64(20)}, {Key: "numRequests", Value: int64(3)}}},
		{Key: "opcounters", Value: bson.D{{Key: "insert", Value: int64(4)}, {Key: "query", Value: int64(5)}}},
		{Key: "globalLock", Value: bson.D{{Key: "currentQueue", Value: bson.D{{Key: "total", Value: int32(2)}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var doc bson.M
	if err := bson.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if _, nested := doc["connections"].(bson.D); !nested {
		t.Fatalf("connections decoded as %T; the test no longer matches the driver", doc["connections"])
	}
	return doc
}

func TestServerStatusReadsNestedDocumentsAsTheDriverDecodesThem(t *testing.T) {
	row := serverStatusRow(decodedServerStatus(t))
	for key, want := range map[string]any{
		"replicaSet": "rs0", "replicaState": "PRIMARY",
		"connectionsCurrent": int64(9), "connectionsAvailable": int64(1),
		"networkBytesIn": int64(10), "networkBytesOut": int64(20), "networkRequests": int64(3),
		"ops_insert": int64(4), "ops_query": int64(5),
	} {
		if row[key] != want {
			t.Errorf("%s = %#v (%T), want %#v", key, row[key], row[key], want)
		}
	}
	if pct, _ := row["connectionsPct"].(float64); pct != 90 {
		t.Errorf("connectionsPct = %v", row["connectionsPct"])
	}
	health := healthRowsFromServer(decodedServerStatus(t))
	if len(health) != 2 {
		t.Fatalf("health rows %+v", health)
	}
}
