package plugin

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxSortKeys caps how many ordering directives one request may carry.
const MaxSortKeys = 8

// SortRows orders rows in place by every sort key in turn, comparing cells by
// what they hold (see CompareCells). No keys → rows unchanged. The sort is
// stable, so equal cells keep their prior order.
func SortRows[R ~map[string]any](rows []R, keys []SortKey) []R {
	if len(keys) == 0 || len(rows) < 2 {
		return rows
	}
	cells := make([][]sortCell, len(rows))
	for i, r := range rows {
		cells[i] = make([]sortCell, len(keys))
		for k, key := range keys {
			cells[i][k] = classify(r[key.Field])
		}
	}
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := cells[order[i]], cells[order[j]]
		for k, key := range keys {
			c := a[k].compare(b[k])
			if c == 0 {
				continue
			}
			if key.Desc {
				return c > 0
			}
			return c < 0
		}
		return false
	})
	sorted := make([]R, len(rows))
	for i, idx := range order {
		sorted[i] = rows[idx]
	}
	copy(rows, sorted)
	return rows
}

// CompareCells orders two cell values by kind, then within the kind: empty
// (nil or blank text) first, then booleans, then numbers (numeric text
// included) compared exactly, then timestamps by instant, then text
// case-insensitively. Ranking kinds keeps the order total, so a column that
// mixes numbers and text still sorts consistently.
func CompareCells(a, b any) int {
	return classify(a).compare(classify(b))
}

type cellRank int

const (
	rankEmpty cellRank = iota
	rankBool
	rankNumber
	rankTime
	rankText
)

type sortCell struct {
	rank cellRank
	num  float64
	// exact holds numbers a float64 cannot represent digit for digit.
	exact *big.Rat
	at    time.Time
	text  string
}

const maxExactFloat = 1 << 53

func classify(v any) sortCell {
	switch n := v.(type) {
	case nil:
		return sortCell{rank: rankEmpty}
	case bool:
		if n {
			return sortCell{rank: rankBool, num: 1}
		}
		return sortCell{rank: rankBool}
	case int:
		return intCell(int64(n))
	case int8:
		return intCell(int64(n))
	case int16:
		return intCell(int64(n))
	case int32:
		return intCell(int64(n))
	case int64:
		return intCell(n)
	case uint:
		return uintCell(uint64(n))
	case uint8:
		return uintCell(uint64(n))
	case uint16:
		return uintCell(uint64(n))
	case uint32:
		return uintCell(uint64(n))
	case uint64:
		return uintCell(n)
	case float32:
		return floatCell(float64(n))
	case float64:
		return floatCell(n)
	case json.Number:
		return textCell(string(n))
	case time.Time:
		return sortCell{rank: rankTime, at: n}
	case *time.Time:
		if n == nil {
			return sortCell{rank: rankEmpty}
		}
		return sortCell{rank: rankTime, at: *n}
	case string:
		return textCell(n)
	case JSONText:
		// A document sorts as its lowercased text, scalars included, the
		// order a database gives its text.
		return sortCell{rank: rankText, text: strings.ToLower(string(n))}
	}
	return textCell(fmt.Sprint(v))
}

func intCell(n int64) sortCell {
	c := sortCell{rank: rankNumber, num: float64(n)}
	if n > maxExactFloat || n < -maxExactFloat {
		c.exact = new(big.Rat).SetInt64(n)
	}
	return c
}

func uintCell(n uint64) sortCell {
	c := sortCell{rank: rankNumber, num: float64(n)}
	if n > maxExactFloat {
		c.exact = new(big.Rat).SetUint64(n)
	}
	return c
}

func floatCell(f float64) sortCell {
	if math.IsNaN(f) {
		return sortCell{rank: rankText, text: "nan"}
	}
	return sortCell{rank: rankNumber, num: f}
}

func textCell(s string) sortCell {
	t := strings.TrimSpace(s)
	if t == "" {
		return sortCell{rank: rankEmpty}
	}
	if IsDecimalText(t) {
		f, _ := strconv.ParseFloat(t, 64)
		c := sortCell{rank: rankNumber, num: f}
		if r, ok := new(big.Rat).SetString(t); ok && !exactFloat(f, r) {
			c.exact = r
		}
		return c
	}
	if at, ok := parseTimestamp(t); ok {
		return sortCell{rank: rankTime, at: at}
	}
	return sortCell{rank: rankText, text: strings.ToLower(t)}
}

func exactFloat(f float64, r *big.Rat) bool {
	if math.IsInf(f, 0) {
		return false
	}
	fr, ok := new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 64))
	return ok && fr.Cmp(r) == 0
}

var timestampLayouts = []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999", "2006-01-02"}

func parseTimestamp(s string) (time.Time, bool) {
	if len(s) < 10 || s[4] != '-' || s[7] != '-' {
		return time.Time{}, false
	}
	for _, layout := range timestampLayouts {
		if at, err := time.Parse(layout, s); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}

func (a sortCell) compare(b sortCell) int {
	if a.rank != b.rank {
		return cmp.Compare(a.rank, b.rank)
	}
	switch a.rank {
	case rankBool:
		return cmp.Compare(a.num, b.num)
	case rankNumber:
		if a.exact == nil && b.exact == nil {
			return cmp.Compare(a.num, b.num)
		}
		if c := cmp.Compare(a.num, b.num); c != 0 && !math.IsInf(a.num, 0) && !math.IsInf(b.num, 0) {
			// Float order is right unless both round to the same value.
			if math.Abs(a.num-b.num) > 1e-9*math.Max(math.Abs(a.num), math.Abs(b.num)) {
				return c
			}
		}
		return a.rat().Cmp(b.rat())
	case rankTime:
		return a.at.Compare(b.at)
	case rankText:
		return strings.Compare(a.text, b.text)
	}
	return 0
}

func (a sortCell) rat() *big.Rat {
	if a.exact != nil {
		return a.exact
	}
	r := new(big.Rat)
	if r.SetFloat64(a.num) == nil {
		return new(big.Rat)
	}
	return r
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
