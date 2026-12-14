package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
)

// ListPage is one response of a list route, decoded with exact numbers.
type ListPage struct {
	Items      []map[string]any
	NextCursor string
	Total      *int
}

// DecodePage reads a list route's JSON response ({items, nextCursor, total}).
// An item that is not an object becomes {"value": item}.
func DecodePage(raw []byte) (ListPage, error) {
	var wire struct {
		Items      json.RawMessage `json:"items"`
		NextCursor string          `json:"nextCursor"`
		Total      *int            `json:"total"`
	}
	// An empty page may come as "items": null (a nil slice); a response
	// without the key is not a list.
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Items == nil || json.Unmarshal(wire.Items, &items) != nil {
		return ListPage{}, fmt.Errorf("%w: the route does not return a list", ErrInvalid)
	}
	page := ListPage{NextCursor: wire.NextCursor, Total: wire.Total, Items: make([]map[string]any, 0, len(items))}
	for _, item := range items {
		dec := json.NewDecoder(bytes.NewReader(item))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return ListPage{}, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		row, ok := v.(map[string]any)
		if !ok {
			row = map[string]any{"value": v}
		}
		page.Items = append(page.Items, row)
	}
	return page, nil
}

// ListState is what a ListPager learned about its source while paging.
type ListState struct {
	total        *int
	TotalChanged bool
}

// Total is the latest row count the source reported.
func (s *ListState) Total() (int, bool) {
	if s.total == nil {
		return 0, false
	}
	return *s.total, true
}

// ListPager adapts a list route to a Pager. It follows the route's cursor; a
// route that never gives one but gives a total is paged by offset, as the
// grid does; a route that gives neither returned everything at once.
//
// Offset paging reads a moving target: rows written meanwhile can shift
// between pages, so some may be skipped or repeated. ListState.TotalChanged
// flags the visible case, a total that moved during the export.
func ListPager(fetch func(ctx context.Context, cursor string, limit int) (ListPage, error)) (Pager, *ListState) {
	state := &ListState{}
	read, cursored := 0, false
	var lastPage [32]byte
	pager := func(ctx context.Context, cursor string, limit int) ([]map[string]any, string, error) {
		page, err := fetch(ctx, cursor, limit)
		if err != nil {
			return nil, "", err
		}
		if page.Total != nil {
			if state.total != nil && *state.total != *page.Total {
				state.TotalChanged = true
			}
			total := *page.Total
			state.total = &total
		}
		cursored = cursored || page.NextCursor != ""
		offset := !cursored && cursor != ""
		if len(page.Items) > 0 {
			// A route that ignores the offset returns the same page again.
			raw, _ := json.Marshal(page.Items)
			sum := sha256.Sum256(raw)
			if offset && sum == lastPage {
				return nil, "", ErrLoop
			}
			lastPage = sum
		}
		read += len(page.Items)
		next := page.NextCursor
		if next == "" && !cursored && page.Total != nil && read < *page.Total && len(page.Items) > 0 {
			next = strconv.Itoa(read)
		}
		return page.Items, next, nil
	}
	return pager, state
}
