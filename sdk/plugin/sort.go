package plugin

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// MaxSortKeys caps how many ordering directives one request may carry.
const MaxSortKeys = 8

// SortRows orders rows in place by every sort key in turn: numeric cells
// (including numeric text) compare numerically, all others case-insensitively as
// text. No keys → rows unchanged. The sort is stable, so equal cells keep their
// prior order.
func SortRows[R ~map[string]any](rows []R, keys []SortKey) []R {
	if len(keys) == 0 {
		return rows
	}
	sort.SliceStable(rows, func(i, j int) bool {
		for _, k := range keys {
			c := CompareCells(rows[i][k.Field], rows[j][k.Field])
			if c == 0 {
				continue
			}
			if k.Desc {
				return c > 0
			}
			return c < 0
		}
		return false
	})
	return rows
}

// CompareCells orders two cell values: numbers (or text that parses as one)
// numerically, everything else by lower-cased text. A nil value reads as empty
// and sorts before any number.
func CompareCells(a, b any) int {
	if an, aok := cellNumber(a); aok {
		if bn, bok := cellNumber(b); bok {
			switch {
			case an < bn:
				return -1
			case an > bn:
				return 1
			default:
				return 0
			}
		}
	}
	return strings.Compare(strings.ToLower(cellText(a)), strings.ToLower(cellText(b)))
}

func cellText(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func cellNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

// parseSort reads the request's sort directives: one `sort` query value per key,
// "-" prefixed for descending. Repeated values keep their order; a field named
// twice keeps its first direction.
func parseSort(values []string) ([]SortKey, error) {
	var out []SortKey
	seen := map[string]bool{}
	for _, raw := range values {
		desc := strings.HasPrefix(raw, "-")
		field := strings.TrimPrefix(raw, "-")
		if strings.TrimSpace(field) == "" || seen[field] {
			continue
		}
		seen[field] = true
		out = append(out, SortKey{Field: field, Desc: desc})
	}
	if len(out) > MaxSortKeys {
		return nil, fmt.Errorf("%w: at most %d sort keys", ErrInvalidInput, MaxSortKeys)
	}
	return out, nil
}
