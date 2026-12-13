package plugin

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// RedactedValue replaces every redacted value before a response leaves the
// server.
const RedactedValue = "********"

// RedactWhen masks Field in every object at Path whose own values match When,
// for name/value tables where only some rows hold a secret (mask "value"
// where "name" contains "password", or where "sensitive" is true). Path is a
// dotted object path; "" is the result itself (and a page's items).
type RedactWhen struct {
	Path  string    `json:"path,omitempty"`
	Field string    `json:"field"`
	When  Condition `json:"when"`
}

// Redaction is everything a route masks: Paths are dotted object paths whose
// last segment may be a case-insensitive glob over key names
// ("config.*password*"), and When holds the row-conditional rules.
type Redaction struct {
	Paths []string
	When  []RedactWhen
}

// Redaction returns what the route masks in its responses.
func (r Route) Redaction() Redaction { return Redaction{Paths: r.Redact, When: r.RedactWhen} }

// Empty reports whether nothing is masked.
func (r Redaction) Empty() bool { return len(r.Paths) == 0 && len(r.When) == 0 }

// RedactionOf joins the redactions of every route.
func RedactionOf(routes []Route) Redaction {
	var out Redaction
	for _, rt := range routes {
		out.Paths = append(out.Paths, rt.Redact...)
		out.When = append(out.When, rt.RedactWhen...)
	}
	return out
}

// covers reports whether a top-level key of the result may be masked.
func (r Redaction) covers(key string) bool {
	for _, p := range r.Paths {
		if !strings.Contains(p, ".") && matchKey(p, key) {
			return true
		}
	}
	for _, rule := range r.When {
		if rule.Path == "" && rule.Field == key {
			return true
		}
	}
	return false
}

// RedactResult returns result with every redacted value replaced by
// RedactedValue. Rules apply to the result itself and to each element of a
// top-level list or a page's "items"; a list met along a path is traversed
// element by element.
func RedactResult(result any, r Redaction) (any, error) {
	if r.Empty() || result == nil {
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
	r.visit(doc, func(obj map[string]any, key string) {
		// An unset value (null or "") stays as is, so the client does not
		// show a secret as set.
		if v := obj[key]; v != nil && v != "" {
			obj[key] = RedactedValue
		}
	})
	return doc, nil
}

// EchoesRedactedValue reports whether a JSON write body sends RedactedValue
// back where r masks a value, i.e. a masked value read earlier would be saved
// over the real secret.
func EchoesRedactedValue(body []byte, r Redaction) bool {
	if r.Empty() || len(body) == 0 {
		return false
	}
	var doc any
	if json.Unmarshal(body, &doc) != nil {
		return false
	}
	found := false
	check := func(obj map[string]any, key string) {
		if obj[key] == RedactedValue {
			found = true
		}
	}
	r.visitPaths(doc, check)
	// A conditional field is checked whatever its row holds now: the write
	// may change the very values the condition reads.
	for _, rule := range r.When {
		eachObject(doc, splitPath(rule.Path), func(obj map[string]any) { check(obj, rule.Field) })
	}
	return found
}

// visit calls mask for every redacted key of every object r applies to.
func (r Redaction) visit(doc any, mask func(obj map[string]any, key string)) {
	r.visitPaths(doc, mask)
	for _, rule := range r.When {
		eachObject(doc, splitPath(rule.Path), func(obj map[string]any) {
			if _, ok := obj[rule.Field]; ok && rule.When.Matches(obj) {
				mask(obj, rule.Field)
			}
		})
	}
}

func (r Redaction) visitPaths(doc any, fn func(obj map[string]any, key string)) {
	for _, p := range r.Paths {
		parts := splitPath(p)
		if len(parts) == 0 {
			continue
		}
		parent, last := parts[:len(parts)-1], parts[len(parts)-1]
		eachObject(doc, parent, func(obj map[string]any) {
			for key := range obj {
				if matchKey(last, key) {
					fn(obj, key)
				}
			}
		})
	}
}

// matchKey matches a key by name, or by a case-insensitive glob when the
// segment holds one.
func matchKey(segment, key string) bool {
	if !strings.ContainsAny(segment, "*?[") {
		return segment == key
	}
	ok, _ := path.Match(strings.ToLower(segment), strings.ToLower(key))
	return ok
}

func splitPath(p string) []string {
	if p == "" {
		return nil
	}
	return strings.Split(p, ".")
}

// eachObject calls fn for every object at parts below doc, and below a page's
// "items" when doc is an object.
func eachObject(doc any, parts []string, fn func(map[string]any)) {
	walkObjects(doc, parts, fn)
	if obj, ok := doc.(map[string]any); ok {
		walkObjects(obj["items"], parts, fn)
	}
}

func walkObjects(node any, parts []string, fn func(map[string]any)) {
	switch v := node.(type) {
	case []any:
		for _, item := range v {
			walkObjects(item, parts, fn)
		}
	case map[string]any:
		if len(parts) == 0 {
			fn(v)
			return
		}
		if next, ok := v[parts[0]]; ok {
			walkObjects(next, parts[1:], fn)
		}
	}
}
