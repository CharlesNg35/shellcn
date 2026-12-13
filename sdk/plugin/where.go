package plugin

import (
	"fmt"
	"sort"
	"strings"
)

// FilterOp is one per-column filter comparison.
type FilterOp string

const (
	FilterEq          FilterOp = "eq"
	FilterNe          FilterOp = "ne"
	FilterContains    FilterOp = "contains"
	FilterNotContains FilterOp = "notcontains"
	FilterStarts      FilterOp = "starts"
	FilterEnds        FilterOp = "ends"
	FilterGt          FilterOp = "gt"
	FilterGte         FilterOp = "gte"
	FilterLt          FilterOp = "lt"
	FilterLte         FilterOp = "lte"
	// FilterNull ("is empty") matches a cell with no value: SQL NULL, or in a
	// schemaless store a missing field, null or "" alike. FilterNotNull is its
	// complement.
	FilterNull    FilterOp = "null"
	FilterNotNull FilterOp = "notnull"
)

// MaxColumnFilters caps how many per-column filters one request may carry.
const MaxColumnFilters = 16

// WherePrefix is the query-key prefix of a per-column filter:
// where.<field>=<op>:<value> (the value is empty for null/notnull).
const WherePrefix = "where."

// ColumnFilter is one per-column condition from the grid's filter row.
type ColumnFilter struct {
	Field string   `json:"field"`
	Op    FilterOp `json:"op"`
	Value string   `json:"value,omitempty"`
}

// Valid reports whether op is a known comparison.
func (op FilterOp) Valid() bool {
	switch op {
	case FilterEq, FilterNe, FilterContains, FilterNotContains, FilterStarts, FilterEnds,
		FilterGt, FilterGte, FilterLt, FilterLte, FilterNull, FilterNotNull:
		return true
	}
	return false
}

// Unary reports whether op takes no value.
func (op FilterOp) Unary() bool { return op == FilterNull || op == FilterNotNull }

// Textual reports whether op matches by substring (case-insensitive).
func (op FilterOp) Textual() bool {
	return op == FilterContains || op == FilterNotContains || op == FilterStarts || op == FilterEnds
}

// ParseColumnFilter reads one where.<field> query value ("op:value").
func ParseColumnFilter(field, raw string) (ColumnFilter, error) {
	if strings.TrimSpace(field) == "" {
		return ColumnFilter{}, fmt.Errorf("%w: filter field is empty", ErrInvalidInput)
	}
	opText, value, _ := strings.Cut(raw, ":")
	op := FilterOp(strings.ToLower(strings.TrimSpace(opText)))
	if !op.Valid() {
		return ColumnFilter{}, fmt.Errorf("%w: unknown filter operator %q", ErrInvalidInput, opText)
	}
	if op.Unary() {
		value = ""
	}
	return ColumnFilter{Field: field, Op: op, Value: value}, nil
}

// parseWhere collects every where.<field> query value, ordered by field so the
// resulting query text is deterministic.
func parseWhere(q map[string][]string) ([]ColumnFilter, error) {
	var out []ColumnFilter
	for key, vals := range q {
		field, ok := strings.CutPrefix(key, WherePrefix)
		if !ok || len(vals) == 0 {
			continue
		}
		f, err := ParseColumnFilter(field, vals[0])
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	if len(out) > MaxColumnFilters {
		return nil, fmt.Errorf("%w: at most %d column filters", ErrInvalidInput, MaxColumnFilters)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Field < out[j].Field })
	return out, nil
}

// MatchCell evaluates one column filter against an in-memory cell value. Order
// comparisons are numeric when both sides read as numbers, else by text.
func (f ColumnFilter) MatchCell(v any) bool {
	blank := v == nil || cellText(v) == ""
	switch f.Op {
	case FilterNull:
		return blank
	case FilterNotNull:
		return !blank
	}
	if v == nil {
		return f.Op == FilterNe || f.Op == FilterNotContains
	}
	text := strings.ToLower(cellText(v))
	want := strings.ToLower(f.Value)
	switch f.Op {
	case FilterContains:
		return strings.Contains(text, want)
	case FilterNotContains:
		return !strings.Contains(text, want)
	case FilterStarts:
		return strings.HasPrefix(text, want)
	case FilterEnds:
		return strings.HasSuffix(text, want)
	case FilterEq:
		return CompareCells(v, f.Value) == 0
	case FilterNe:
		return CompareCells(v, f.Value) != 0
	case FilterGt:
		return CompareCells(v, f.Value) > 0
	case FilterGte:
		return CompareCells(v, f.Value) >= 0
	case FilterLt:
		return CompareCells(v, f.Value) < 0
	case FilterLte:
		return CompareCells(v, f.Value) <= 0
	}
	return false
}

// WhereRows keeps rows matching every column filter.
func WhereRows[R ~map[string]any](rows []R, filters []ColumnFilter) []R {
	if len(filters) == 0 {
		return rows
	}
	out := make([]R, 0, len(rows))
	for _, r := range rows {
		ok := true
		for _, f := range filters {
			if !f.MatchCell(r[f.Field]) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, r)
		}
	}
	return out
}

// LikePattern escapes a user term for a SQL LIKE with the given escape char and
// wraps it for op (contains/starts/ends).
func LikePattern(op FilterOp, term string, escape byte) string {
	esc := string(escape)
	r := strings.NewReplacer(esc, esc+esc, "%", esc+"%", "_", esc+"_")
	body := r.Replace(term)
	switch op {
	case FilterStarts:
		return body + "%"
	case FilterEnds:
		return "%" + body
	default:
		return "%" + body + "%"
	}
}
