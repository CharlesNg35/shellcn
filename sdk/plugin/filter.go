package plugin

import (
	"fmt"
	"strings"
)

// FilterRows applies the table's case-insensitive free-text search.
func FilterRows[R ~map[string]any](rows []R, term string) []R {
	term = strings.ToLower(strings.TrimSpace(term))
	if term == "" {
		return rows
	}
	out := make([]R, 0, len(rows))
	for _, r := range rows {
		for k, v := range r {
			if IsRowMeta(k) {
				continue
			}
			if strings.Contains(strings.ToLower(fmt.Sprint(v)), term) {
				out = append(out, r)
				break
			}
		}
	}
	return out
}
