package plugin

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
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

// previewAuditItems bounds each list a previewed action writes to its audit
// event; the counts stay exact.
const previewAuditItems = 50

// previewAuditTail leaves room for " … and N more" inside AuditDetailMaxValue.
const previewAuditTail = 24

// AuditPreview records on the route's audit event, through AuditDetail, what a
// previewed confirm asked for and what it did: "requested" (the ids), "done"
// (the names acted on) and "skipped" (each name with its reason). Each reads
// "N: a, b, … and M more", whole items only, within the detail value cap.
// Like AuditDetail it is not safe for concurrent use: call it once, from the
// handler's own goroutine, after the per-item work is done.
func AuditPreview(rc *RequestContext, requested []string, out PreviewOutcome) {
	skipped := make([]string, len(out.Skipped))
	for i, s := range out.Skipped {
		name := s.Name
		if name == "" {
			name = s.ID
		}
		skipped[i] = name + " (" + s.Reason + ")"
	}
	rc.AuditDetail("requested", auditList(requested))
	rc.AuditDetail("done", auditList(out.Done))
	rc.AuditDetail("skipped", auditList(skipped))
}

func auditList(items []string) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(len(items)))
	shown := 0
	for _, it := range items {
		sep := ", "
		if shown == 0 {
			sep = ": "
		}
		if shown == previewAuditItems ||
			utf8.RuneCountInString(b.String())+utf8.RuneCountInString(sep+it)+previewAuditTail > AuditDetailMaxValue {
			break
		}
		b.WriteString(sep + it)
		shown++
	}
	if rest := len(items) - shown; rest > 0 {
		fmt.Fprintf(&b, " … and %d more", rest)
	}
	return b.String()
}
