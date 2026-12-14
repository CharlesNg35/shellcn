package sqldb

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// CountFilterKey is the page filter a caller sets (filter.count=exact) to ask a
// table listing for a precise row count. Counting a SQL table is a full scan on
// every page and every refresh, so it is opt-in.
const CountFilterKey = "count"

// CountExact is the CountFilterKey value that opts into the exact count.
const CountExact = "exact"

// ExactCountRequested reports whether the request opted into the exact row count.
func ExactCountRequested(p plugin.PageRequest) bool {
	return strings.EqualFold(strings.TrimSpace(p.Filter[CountFilterKey]), CountExact)
}

// CheckViewColumns accepts sort and filter fields only when they name one of
// the table's real columns (cols) that is not redacted. Any other identifier
// the database could resolve (a table alias is the whole row) or a redacted
// column would let a reader probe hidden values one comparison at a time.
func CheckViewColumns(p plugin.PageRequest, cols []string, mask plugin.ColumnMask) error {
	known := make(map[string]bool, len(cols))
	for _, c := range cols {
		known[c] = true
	}
	check := func(field, verb string) error {
		if !known[field] {
			return fmt.Errorf("%w: unknown column %q", plugin.ErrInvalidInput, field)
		}
		if mask.Masks(field) {
			return fmt.Errorf("%w: column %q is redacted and cannot be %s", plugin.ErrInvalidInput, field, verb)
		}
		return nil
	}
	for _, k := range p.Sort {
		if err := check(k.Field, "sorted"); err != nil {
			return err
		}
	}
	for _, f := range p.Where {
		if err := check(f.Field, "filtered"); err != nil {
			return err
		}
	}
	return nil
}

// NeedsViewColumns reports whether serving p requires the table's column list:
// a free-text search, a sort or a column filter.
func NeedsViewColumns(p plugin.PageRequest) bool {
	return p.Search() != "" || len(p.Sort) > 0 || len(p.Where) > 0
}

// SearchableColumns are the columns a free-text search may match: never a
// redacted one, whose value would otherwise leak through the match.
func SearchableColumns(cols []string, mask plugin.ColumnMask) []string {
	out := make([]string, 0, len(cols))
	for _, c := range cols {
		if !mask.Masks(c) {
			out = append(out, c)
		}
	}
	return out
}

// TieBreak is the key columns a paged query appends to its ORDER BY, so rows
// never repeat or vanish between offset pages; none when a key is redacted.
func TieBreak(pk []string, mask plugin.ColumnMask) []string {
	if mask.MasksAny(pk) {
		return nil
	}
	return pk
}

// PageLimit clamps a requested page size to the plugin's row limit, falling back
// to it when the request omits one.
func PageLimit(limit, rowLimit int) int {
	if rowLimit > 0 && (limit <= 0 || limit > rowLimit) {
		return rowLimit
	}
	if limit <= 0 {
		return plugin.DefaultPageLimit
	}
	return limit
}

// OverFetch is the row count to ask the driver for when serving a page of size
// limit: one extra row, whose presence means another page follows — cheaper than
// counting the table just to know whether a next cursor exists.
func OverFetch(limit int) int {
	if limit <= 0 {
		return 0
	}
	return limit + 1
}

// TrimOverFetch cuts an over-fetched result back to one page and reports whether
// more rows follow.
func TrimOverFetch[T any](rows []T, limit int) ([]T, bool) {
	if limit > 0 && len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}

// OffsetPage assembles a bounded offset-cursor page. total stays nil — the grid
// then pages by cursor — unless the caller opted into an exact count, or the
// whole collection fit in the first page, where its size is exact and free.
func OffsetPage[T any](items []T, offset int, more bool, total *int) plugin.Page[T] {
	next := ""
	if more {
		next = strconv.Itoa(offset + len(items))
	}
	if total == nil && offset == 0 && !more {
		n := len(items)
		total = &n
	}
	return plugin.Page[T]{Items: items, NextCursor: next, Total: total}
}
