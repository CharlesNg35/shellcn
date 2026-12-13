package mongodb

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func documentRow(database, collection string, doc bson.M) (plugin.TableRow, error) {
	id, ok := doc["_id"]
	if !ok {
		return nil, fmt.Errorf("%w: document is missing _id", plugin.ErrUnavailable)
	}
	encoded, err := encodeDocumentID(database, collection, id)
	if err != nil {
		return nil, err
	}
	out := plugin.TableRow{}
	for key, value := range bsonMap(doc) {
		out[key] = displayValue(key, value)
	}
	out[plugin.RowRef] = plugin.ResourceIdentity{Kind: "document", Name: idLabel(id), UID: encoded}
	return out, nil
}

func bsonMap(doc bson.M) map[string]any {
	out, err := displayDocument(doc)
	if err != nil {
		return map[string]any{}
	}
	return out
}

func compactJSON(value any) string {
	raw, err := json.Marshal(value)
	if err == nil {
		return string(raw)
	}
	raw, err = bson.MarshalExtJSON(value, false, false)
	if err == nil {
		return string(raw)
	}
	return fmt.Sprint(value)
}

func displayValue(key string, value any) any {
	if display, ok := idDisplayValue(key, value); ok {
		return display
	}
	return plainValue(value)
}

// plainValue unwraps relaxed Extended JSON scalars into what a grid shows:
// Decimal128 and 64-bit integers as their exact digits, dates as ISO text,
// ObjectIds as hex. Documents and arrays stay structured (with their leaves
// unwrapped) so the grid can summarize them and open a tree view.
func plainValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		if scalar, ok := extScalar(v); ok {
			return scalar
		}
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = plainValue(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = plainValue(item)
		}
		return out
	default:
		return v
	}
}

func extScalar(v map[string]any) (any, bool) {
	if len(v) != 1 {
		return nil, false
	}
	for _, key := range []string{"$numberDecimal", "$numberLong", "$numberDouble", "$numberInt", "$oid", "$symbol"} {
		if s, ok := v[key].(string); ok {
			return s, true
		}
	}
	switch d := v["$date"].(type) {
	case string:
		return d, true
	case map[string]any:
		if s, ok := d["$numberLong"].(string); ok {
			return s, true
		}
	}
	return nil, false
}

func idDisplayValue(key string, value any) (string, bool) {
	if !sqldb.IDLikeColumn(key) {
		return "", false
	}
	switch v := value.(type) {
	case map[string]any:
		if oid, ok := stringMapValue(v, "$oid"); ok {
			return oid, true
		}
		rawBinary, ok := v["$binary"].(map[string]any)
		if !ok {
			return "", false
		}
		data, ok := stringMapValue(rawBinary, "base64")
		if !ok {
			return "", false
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return "", false
		}
		return sqldb.FormatBinaryID(key, raw)
	case []any:
		raw, ok := byteSlice(v)
		if !ok {
			return "", false
		}
		return sqldb.FormatBinaryID(key, raw)
	default:
		return "", false
	}
}

func stringMapValue(values map[string]any, key string) (string, bool) {
	value, ok := values[key].(string)
	return value, ok && strings.TrimSpace(value) != ""
}

func byteSlice(values []any) ([]byte, bool) {
	out := make([]byte, 0, len(values))
	for _, value := range values {
		b, ok := byteValue(value)
		if !ok {
			return nil, false
		}
		out = append(out, b)
	}
	return out, true
}

func byteValue(value any) (byte, bool) {
	switch v := value.(type) {
	case int:
		if v >= 0 && v <= 255 {
			return byte(v), true
		}
	case int32:
		if v >= 0 && v <= 255 {
			return byte(v), true
		}
	case int64:
		if v >= 0 && v <= 255 {
			return byte(v), true
		}
	case float64:
		if v >= 0 && v <= 255 && v == float64(byte(v)) {
			return byte(v), true
		}
	}
	return 0, false
}

func boolField(value any) bool {
	b, _ := value.(bool)
	return b
}

func numberValue(value any) int64 {
	switch n := value.(type) {
	case int32:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}
