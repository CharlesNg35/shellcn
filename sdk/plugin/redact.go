package plugin

import (
	"encoding/json"
	"fmt"
	"strings"
)

// RedactedValue replaces every redacted value before a response leaves the
// server.
const RedactedValue = "********"

// RedactWhen masks Field in every object at Path whose own values match When,
// for name/value tables where only some rows hold a secret (mask "value"
// where "name" contains "password", or where "sensitive" is true). String
// comparisons in When ignore case, so "password" also matches DB_PASSWORD.
// Path is a dotted object path; "" is the result itself (and a page's items).
type RedactWhen struct {
	Path  string    `json:"path,omitempty"`
	Field string    `json:"field"`
	When  Condition `json:"when"`
}

// Redaction is everything a route masks: Paths are dotted object paths, every
// segment matched regardless of case, whose last segment may be a glob over
// key names, where * matches
// any run of characters including "/" and "." ("config.*password*" masks
// "app/db/password"), When holds the row-conditional rules, and Credentials
// are paths whose strings only have their embedded credentials masked.
type Redaction struct {
	Paths       []string
	When        []RedactWhen
	Credentials []string
}

// Redaction returns what the route masks in its responses.
func (r Route) Redaction() Redaction {
	return Redaction{Paths: r.Redact, When: r.RedactWhen, Credentials: r.RedactCredentials}
}

// Empty reports whether nothing is masked.
func (r Redaction) Empty() bool {
	return len(r.Paths) == 0 && len(r.When) == 0 && len(r.Credentials) == 0
}

// RedactionOf joins the redactions of every route.
func RedactionOf(routes []Route) Redaction {
	var out Redaction
	for _, rt := range routes {
		out.Paths = append(out.Paths, rt.Redact...)
		out.When = append(out.When, rt.RedactWhen...)
		out.Credentials = append(out.Credentials, rt.RedactCredentials...)
	}
	return out
}

// alwaysCovers reports whether a top-level key of the result is masked
// whatever the response holds; a conditional rule does not count.
func (r Redaction) alwaysCovers(key string) bool {
	for _, p := range r.Paths {
		if !strings.Contains(p, ".") && matchKey(p, key) {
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
	eachPath(doc, r.Credentials, func(obj map[string]any, key string) {
		if v, ok := obj[key].(string); ok {
			obj[key] = MaskCredentials(v)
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
	eachPath(doc, r.Credentials, func(obj map[string]any, key string) {
		if v, ok := obj[key].(string); ok && strings.Contains(v, RedactedValue) {
			found = true
		}
	})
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
			if _, ok := obj[rule.Field]; ok && rule.When.matchesFold(obj) {
				mask(obj, rule.Field)
			}
		})
	}
}

func (r Redaction) visitPaths(doc any, fn func(obj map[string]any, key string)) {
	eachPath(doc, r.Paths, fn)
}

// eachPath calls fn for every key that one of paths names in doc.
func eachPath(doc any, paths []string, fn func(obj map[string]any, key string)) {
	for _, p := range paths {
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

// matchKey matches a key by name regardless of case, or by a case-insensitive
// glob when the segment holds one: * is any run of characters, ? exactly one.
func matchKey(segment, key string) bool {
	if !strings.ContainsAny(segment, "*?") {
		return strings.EqualFold(segment, key)
	}
	return globFold([]rune(strings.ToLower(segment)), []rune(strings.ToLower(key)))
}

func globFold(pattern, s []rune) bool {
	star, mark := -1, 0
	for i, j := 0, 0; j < len(s); {
		switch {
		case i < len(pattern) && (pattern[i] == '?' || pattern[i] == s[j]):
			i++
			j++
		case i < len(pattern) && pattern[i] == '*':
			star, mark = i, j
			i++
		case star >= 0:
			i = star + 1
			mark++
			j = mark
		default:
			return false
		}
		if j == len(s) {
			for i < len(pattern) && pattern[i] == '*' {
				i++
			}
			return i == len(pattern)
		}
	}
	for _, c := range pattern {
		if c != '*' {
			return false
		}
	}
	return true
}

// matchesFold evaluates c with string values compared regardless of case.
func (c Condition) matchesFold(values map[string]any) bool {
	folded := make(map[string]any, len(values))
	for k, v := range values {
		folded[k] = foldValue(v)
	}
	return foldCondition(c).Matches(folded)
}

func foldCondition(c Condition) *Condition {
	out := c
	out.AllOf = foldRules(c.AllOf)
	out.AnyOf = foldRules(c.AnyOf)
	out.All = foldConditions(c.All)
	out.Any = foldConditions(c.Any)
	if c.Not != nil {
		out.Not = foldCondition(*c.Not)
	}
	return &out
}

func foldConditions(cs []Condition) []Condition {
	if cs == nil {
		return nil
	}
	out := make([]Condition, len(cs))
	for i, c := range cs {
		out[i] = *foldCondition(c)
	}
	return out
}

func foldRules(rules []Rule) []Rule {
	if rules == nil {
		return nil
	}
	out := make([]Rule, len(rules))
	for i, r := range rules {
		out[i] = r
		out[i].Value = foldValue(r.Value)
	}
	return out
}

func foldValue(v any) any {
	switch t := v.(type) {
	case string:
		return strings.ToLower(t)
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = foldValue(item)
		}
		return out
	case []string:
		out := make([]string, len(t))
		for i, item := range t {
			out[i] = strings.ToLower(item)
		}
		return out
	}
	return v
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
		for key, next := range v {
			if strings.EqualFold(key, parts[0]) {
				walkObjects(next, parts[1:], fn)
			}
		}
	}
}
