package plugin

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// The condition and validation semantics in this file and fieldvalidate.go are
// mirrored by the browser (web/src/panels/form/condition.ts and collect.ts) and
// pinned by the shared vectors in testdata/conditions.json. Change both sides
// together.

// Matches evaluates the condition against values with the same semantics as
// the browser; a nil condition always matches.
func (c *Condition) Matches(values map[string]any) bool { return visible(c, values) }

func visible(cond *Condition, values map[string]any) bool {
	if cond == nil {
		return true
	}
	for _, rule := range cond.AllOf {
		if !matchRule(rule, resolveField(values, rule.Field)) {
			return false
		}
	}
	if len(cond.AnyOf) > 0 && !anyRule(cond.AnyOf, values) {
		return false
	}
	for i := range cond.All {
		if !visible(&cond.All[i], values) {
			return false
		}
	}
	if len(cond.Any) > 0 {
		matched := false
		for i := range cond.Any {
			if visible(&cond.Any[i], values) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return cond.Not == nil || !visible(cond.Not, values)
}

func anyRule(rules []Rule, values map[string]any) bool {
	for _, rule := range rules {
		if matchRule(rule, resolveField(values, rule.Field)) {
			return true
		}
	}
	return false
}

// resolveField reads a condition field, supporting dotted paths (e.g. "can.delete").
// An exact key wins first, so existing flat keys keep working unchanged.
func resolveField(values map[string]any, path string) any {
	if v, ok := values[path]; ok {
		return v
	}
	var cur any = values
	for _, seg := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[seg]
	}
	return cur
}

func matchRule(rule Rule, value any) bool {
	switch rule.Op {
	case OpEq:
		return looseEqual(value, rule.Value)
	case OpNeq:
		return !looseEqual(value, rule.Value)
	case OpIn:
		return inList(value, rule.Value)
	case OpNin:
		return !inList(value, rule.Value)
	case OpEmpty:
		return emptyValue(value)
	case OpNotEmpty:
		return !emptyValue(value)
	case OpGt, OpLt, OpGte, OpLte:
		return compareNumbers(rule.Op, value, rule.Value)
	case OpContains:
		return containsValue(value, rule.Value)
	default:
		return false
	}
}

func inList(value, list any) bool {
	for _, item := range asList(list) {
		if looseEqual(value, item) {
			return true
		}
	}
	return false
}

// looseEqual compares the canonical string forms, so a numeric 22 equals the
// string "22" and true equals "true" on both the server and the browser.
func looseEqual(a, b any) bool {
	return scalarString(a) == scalarString(b)
}

// scalarString is the canonical text of a value: "" for nil, the shortest
// round-trip form for numbers, and JSON for composites.
func scalarString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return formatNumber(f)
		}
		return x.String()
	}
	if n, ok := numberValue(v); ok {
		return formatNumber(n)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func formatNumber(f float64) string {
	if math.Abs(f) >= 1e21 {
		return strconv.FormatFloat(f, 'g', -1, 64)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func compareNumbers(op Operator, a, b any) bool {
	x, ok1 := toNumber(a)
	y, ok2 := toNumber(b)
	if !ok1 || !ok2 {
		return false
	}
	switch op {
	case OpGt:
		return x > y
	case OpLt:
		return x < y
	case OpGte:
		return x >= y
	case OpLte:
		return x <= y
	default:
		return false
	}
}

func toNumber(v any) (float64, bool) {
	if n, ok := numberValue(v); ok {
		return n, true
	}
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, false
		}
		n, err := strconv.ParseFloat(s, 64)
		return n, err == nil && !math.IsInf(n, 0)
	}
	return 0, false
}

func numberValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case int32:
		return float64(v), true
	case json.Number:
		n, err := v.Float64()
		return n, err == nil
	default:
		return 0, false
	}
}

func containsValue(value, want any) bool {
	if list, ok := value.([]any); ok {
		return inList(want, list)
	}
	return strings.Contains(scalarString(value), scalarString(want))
}

func asList(value any) []any {
	switch v := value.(type) {
	case []any:
		return v
	case []string:
		return toAnyList(v)
	case []int:
		return toAnyList(v)
	case []float64:
		return toAnyList(v)
	default:
		return []any{value}
	}
}

func toAnyList[T any](items []T) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

// emptyValue treats nil, whitespace-only strings, and empty lists or maps as
// empty.
func emptyValue(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	default:
		return false
	}
}
