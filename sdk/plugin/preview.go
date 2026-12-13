package plugin

import (
	"encoding/json"
	"fmt"
)

// PreviewIDsKey is the body key a previewed action's confirm posts its listed
// ids under.
const PreviewIDsKey = "ids"

// MaxPreviewIDs bounds what one previewed confirm lists and posts; the dialog
// says so when more match.
const MaxPreviewIDs = 1000

// PreviewSkip is a listed item the route left alone, with why.
type PreviewSkip struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
}

// PreviewOutcome reports a previewed action per listed item: the names it
// acted on and the ones it skipped because they no longer qualify.
type PreviewOutcome struct {
	OK      bool          `json:"ok"`
	Done    []string      `json:"done"`
	Skipped []PreviewSkip `json:"skipped,omitempty"`
}

// PreviewIDs reads the ids a previewed confirm posted. A handler acts only on
// these, and only where each still qualifies, reporting the rest as skipped:
// what became eligible after the user reviewed the list is never touched.
func PreviewIDs(rc *RequestContext) ([]string, error) {
	var body map[string]json.RawMessage
	if err := json.Unmarshal(rc.Body(), &body); err != nil {
		return nil, fmt.Errorf("%w: expected {%q: [...]}", ErrInvalidInput, PreviewIDsKey)
	}
	for key := range body {
		if key != PreviewIDsKey {
			return nil, fmt.Errorf("%w: unknown field %q", ErrInvalidInput, key)
		}
	}
	var ids []string
	if err := json.Unmarshal(body[PreviewIDsKey], &ids); err != nil || len(ids) == 0 {
		return nil, fmt.Errorf("%w: %q must list at least one id", ErrInvalidInput, PreviewIDsKey)
	}
	if len(ids) > MaxPreviewIDs {
		return nil, fmt.Errorf("%w: at most %d ids per confirm", ErrInvalidInput, MaxPreviewIDs)
	}
	seen := make(map[string]bool, len(ids))
	out := ids[:0]
	for _, id := range ids {
		if id == "" {
			return nil, fmt.Errorf("%w: an id is empty", ErrInvalidInput)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}
