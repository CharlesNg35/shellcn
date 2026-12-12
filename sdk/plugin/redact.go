package plugin

import (
	"encoding/json"
	"fmt"
	"strings"
)

// RedactedValue replaces every redacted value before a response leaves the
// server.
const RedactedValue = "********"

// RedactResult returns result with the given keys (dotted paths allowed)
// replaced by RedactedValue, in the object itself and in each element of a
// page's "items". A result that is not a JSON object is returned unchanged.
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
	obj, ok := doc.(map[string]any)
	if !ok {
		if list, isList := doc.([]any); isList {
			redactList(list, keys)
		}
		return doc, nil
	}
	redactObject(obj, keys)
	if items, ok := obj["items"].([]any); ok {
		redactList(items, keys)
	}
	return obj, nil
}

func redactList(list []any, keys []string) {
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			redactObject(m, keys)
		}
	}
}

func redactObject(obj map[string]any, keys []string) {
	for _, key := range keys {
		if _, ok := obj[key]; ok {
			obj[key] = RedactedValue
			continue
		}
		parts := strings.Split(key, ".")
		cur := obj
		for i, part := range parts {
			if i == len(parts)-1 {
				if _, ok := cur[part]; ok {
					cur[part] = RedactedValue
				}
				break
			}
			next, ok := cur[part].(map[string]any)
			if !ok {
				break
			}
			cur = next
		}
	}
}
