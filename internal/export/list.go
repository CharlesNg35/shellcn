package export

import (
	"bytes"
	"context"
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
		Items      *[]json.RawMessage `json:"items"`
		NextCursor string             `json:"nextCursor"`
		Total      *int               `json:"total"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Items == nil {
		return ListPage{}, fmt.Errorf("%w: the route does not return a list", ErrInvalid)
	}
	page := ListPage{NextCursor: wire.NextCursor, Total: wire.Total, Items: make([]map[string]any, 0, len(*wire.Items))}
	for _, item := range *wire.Items {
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

// ListPager adapts a list route to a Pager. It follows the route's cursor; a
// route that gives a total but no cursor is paged by offset, as the grid does;
// a route that gives neither returned everything at once.
func ListPager(fetch func(ctx context.Context, cursor string, limit int) (ListPage, error)) Pager {
	read := 0
	return func(ctx context.Context, cursor string, limit int) ([]map[string]any, string, error) {
		page, err := fetch(ctx, cursor, limit)
		if err != nil {
			return nil, "", err
		}
		read += len(page.Items)
		next := page.NextCursor
		if next == "" && page.Total != nil && read < *page.Total && len(page.Items) > 0 {
			next = strconv.Itoa(read)
		}
		return page.Items, next, nil
	}
}
