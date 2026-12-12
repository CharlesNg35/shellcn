package plugin

import (
	"encoding/json"
	"fmt"
	"strings"
)

// RedactedValue replaces every redacted value before a response leaves the
// server.
const RedactedValue = "********"

// RedactResult returns result with the given keys replaced by RedactedValue.
// Keys are dotted object paths applied to the result itself and to each
// element of a top-level list or a page's "items"; a list met along a path is
// traversed element by element.
func RedactResult(result any, keys []string) (any, error) {
	if len(keys) == 0 || result == nil {
		return result, nil
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("redact: %w", err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("redact: %w", err)
	}
	for _, key := range keys {
		parts := strings.Split(key, ".")
		redactPath(doc, parts)
		if obj, ok := doc.(map[string]any); ok {
			redactPath(obj["items"], parts)
		}
	}
	return doc, nil
}

func redactPath(node any, parts []string) {
	switch v := node.(type) {
	case []any:
		for _, item := range v {
			redactPath(item, parts)
		}
	case map[string]any:
		value, ok := v[parts[0]]
		if !ok {
			return
		}
		if len(parts) == 1 {
			// An unset value (null or "") stays as is, so the client does not
			// show a secret as set.
			if value != nil && value != "" {
				v[parts[0]] = RedactedValue
			}
			return
		}
		redactPath(value, parts[1:])
	}
}
