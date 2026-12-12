package plugin

import (
	"fmt"
	"strconv"
)

// OffsetCursor reads an offset cursor ("" → 0).
func OffsetCursor(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: cursor must be an offset", ErrInvalidInput)
	}
	return n, nil
}

// QueryRows applies the request's search box, column filters and sort to rows a
// handler holds in memory. Sort falls back to defaultSort when the request has
// none.
func QueryRows[R ~map[string]any](rows []R, req PageRequest, defaultSort ...SortKey) []R {
	rows = FilterRows(rows, req.Search())
	rows = WhereRows(rows, req.Where)
	keys := req.Sort
	if len(keys) == 0 {
		keys = defaultSort
	}
	return SortRows(rows, keys)
}

// SliceRows serves one offset-cursor page of already filtered and sorted rows,
// with the exact total.
func SliceRows[R ~map[string]any](rows []R, req PageRequest) (Page[R], error) {
	start, err := OffsetCursor(req.Cursor)
	if err != nil {
		return Page[R]{}, err
	}
	total := len(rows)
	start = min(start, total)
	end := total
	if req.Limit > 0 {
		end = min(start+req.Limit, total)
	}
	next := ""
	if end < total {
		next = strconv.Itoa(end)
	}
	items := rows[start:end]
	if items == nil {
		items = []R{}
	}
	return Page[R]{Items: items, NextCursor: next, Total: &total}, nil
}

// PageRows is the whole in-memory list contract: search, column filters, sort
// (defaultSort when the grid sends none) and an offset-cursor page.
func PageRows[R ~map[string]any](rc *RequestContext, rows []R, defaultSort ...SortKey) (Page[R], error) {
	req, err := rc.Page()
	if err != nil {
		return Page[R]{}, err
	}
	return SliceRows(QueryRows(rows, req, defaultSort...), req)
}
