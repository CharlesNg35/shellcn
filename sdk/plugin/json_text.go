package plugin

import (
	"bytes"
	"encoding/json"
)

// JSONTextKey is the one key of the object a JSONText cell is sent as.
const JSONTextKey = "$json"

// JSONText is a JSON document value, such as a json or jsonb column, kept as
// its exact text. It is sent as {"$json": "<text>"}, so the document survives
// any JSON round trip unchanged (integers beyond 2^53, 1e400, duplicate keys)
// and a JSON null stays distinct from a missing value (a nil cell).
type JSONText string

// MarshalJSON sends the document as a {"$json": text} object.
func (t JSONText) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{JSONTextKey: string(t)})
}

// AsJSONText reports whether v is a JSON document cell, whether still typed or
// already decoded into its wire object, and returns its exact text. Apply it
// only to a column known to hold documents: elsewhere an object of the same
// shape, such as a label map, is ordinary data.
func AsJSONText(v any) (string, bool) {
	switch x := v.(type) {
	case JSONText:
		return string(x), true
	case map[string]any:
		if len(x) != 1 {
			return "", false
		}
		s, ok := x[JSONTextKey].(string)
		return s, ok
	case map[string]string:
		if len(x) != 1 {
			return "", false
		}
		s, ok := x[JSONTextKey]
		return s, ok
	}
	return "", false
}

// CompactJSONText returns a valid document on one line with its numbers,
// strings and keys untouched; ok is false when text is not valid JSON.
func CompactJSONText(text string) (json.RawMessage, bool) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(text)); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}
