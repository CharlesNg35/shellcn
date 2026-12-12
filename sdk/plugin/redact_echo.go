package plugin

import (
	"encoding/json"
	"strings"
)

// RedactedKeys returns every redact path the routes declare.
func RedactedKeys(routes []Route) []string {
	var keys []string
	for _, rt := range routes {
		keys = append(keys, rt.Redact...)
	}
	return keys
}

// EchoesRedactedValue reports whether a JSON write body sends RedactedValue
// back at one of the redacted paths, i.e. a masked value read earlier would be
// saved over the real secret.
func EchoesRedactedValue(body []byte, keys []string) bool {
	if len(keys) == 0 || len(body) == 0 {
		return false
	}
	var doc any
	if json.Unmarshal(body, &doc) != nil {
		return false
	}
	for _, key := range keys {
		parts := strings.Split(key, ".")
		if holdsMask(doc, parts) {
			return true
		}
		if obj, ok := doc.(map[string]any); ok && holdsMask(obj["items"], parts) {
			return true
		}
	}
	return false
}

func holdsMask(node any, parts []string) bool {
	switch v := node.(type) {
	case []any:
		for _, item := range v {
			if holdsMask(item, parts) {
				return true
			}
		}
	case map[string]any:
		value, ok := v[parts[0]]
		if !ok {
			return false
		}
		if len(parts) == 1 {
			return value == RedactedValue
		}
		return holdsMask(value, parts[1:])
	}
	return false
}
