package plugin

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ErrInvalidCursor is returned for a cursor the server did not issue.
var ErrInvalidCursor = fmt.Errorf("%w: invalid cursor", ErrInvalidInput)

// OffsetCursor reads an offset cursor ("" → 0).
func OffsetCursor(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, ErrInvalidCursor
	}
	return n, nil
}

// TokenCursor is a position in a listing the upstream pages with its own
// continuation token: Offset rows into the page that Token starts.
type TokenCursor struct {
	Token  string `json:"t,omitempty"`
	Offset int    `json:"o,omitempty"`
}

// Encode returns the opaque cursor, "" for the start of the listing.
func (c TokenCursor) Encode() string {
	if c.Token == "" && c.Offset <= 0 {
		return ""
	}
	data, err := json.Marshal(c)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(data)
}

// DecodeTokenCursor reads an encoded TokenCursor. A bare number is accepted
// as an offset into the first page, because the grid falls back to a numeric
// offset when it holds no cursor of ours.
func DecodeTokenCursor(raw string) (TokenCursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return TokenCursor{}, nil
	}
	if offset, err := strconv.Atoi(raw); err == nil {
		if offset < 0 {
			return TokenCursor{}, ErrInvalidCursor
		}
		return TokenCursor{Offset: offset}, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return TokenCursor{}, ErrInvalidCursor
	}
	var out TokenCursor
	if err := json.Unmarshal(data, &out); err != nil || out.Offset < 0 {
		return TokenCursor{}, ErrInvalidCursor
	}
	return out, nil
}

// ScanBudget is how many rows a bounded scan should read for this request:
// limit, but never short of the end of the requested page, so a deep page
// keeps scanning instead of stopping with rows the client cannot reach.
func ScanBudget(rc *RequestContext, limit int) int {
	req, err := rc.Page()
	if err != nil {
		return limit
	}
	offset, err := OffsetCursor(req.Cursor)
	if err != nil {
		return limit
	}
	return max(limit, offset+req.Limit+1)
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
