package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// errConfirmationRequired refuses a critical request that does not carry the
// typed confirmation; the UI answers it by asking for the phrase and retrying.
var errConfirmationRequired = errors.New("confirmation required")

// auditConfirmedKey records the confirmation a critical request ran with. It
// is reserved, so no plugin can write it.
const auditConfirmedKey = "confirmed"

// requestConfirmation reads the confirmation header. The phrase is not a
// secret, but it is the caller's text: it is cleaned before it is audited and
// never echoed in an error.
func requestConfirmation(r *http.Request) (string, error) {
	raw := r.Header.Get(plugin.ConfirmHeader)
	if raw == "" {
		return "", nil
	}
	if len(raw) > plugin.ConfirmHeaderMaxBytes {
		return "", fmt.Errorf("%w: the confirmation is longer than %d bytes", plugin.ErrInvalidInput, plugin.ConfirmHeaderMaxBytes)
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil {
		return "", fmt.Errorf("%w: the confirmation is not percent-encoded", plugin.ErrInvalidInput)
	}
	return cleanConfirmation(decoded), nil
}

func cleanConfirmation(s string) string { return plugin.CanonicalPhrase(s) }

// confirmationError holds a critical request until it carries the expected
// phrase. The prompt is returned with the 428 so any client can show what
// will run and ask for exactly that phrase.
type confirmationError struct{ prompt confirmPrompt }

// confirmPrompt is the 428's description of a held request.
type confirmPrompt struct {
	Expected string   `json:"expected"`
	Action   string   `json:"action"`
	Targets  []string `json:"targets,omitempty"`
	Count    int      `json:"count,omitempty"`
	// Context is every route parameter of the request, so the dialog shows
	// the whole target (schema and table, namespace and name).
	Context []promptContext `json:"context,omitempty"`
	// Reversible says the action can be undone, so the dialog does not claim
	// otherwise; the phrase is still required.
	Reversible bool `json:"reversible,omitempty"`
}

func (e *confirmationError) Error() string {
	if e.prompt.Count > 0 {
		return fmt.Sprintf("%v: %s acts on %d targets; confirm it by typing %d", errConfirmationRequired, e.prompt.Action, e.prompt.Count, e.prompt.Count)
	}
	return fmt.Sprintf("%v: %s is critical; confirm it by typing %s", errConfirmationRequired, e.prompt.Action, e.prompt.Expected)
}

func (e *confirmationError) Unwrap() error { return errConfirmationRequired }

// heldPrompt is the prompt of a held request, if err is one.
func heldPrompt(err error) *confirmPrompt {
	var held *confirmationError
	if errors.As(err, &held) {
		return &held.prompt
	}
	return nil
}

// checkConfirmation compares what was typed with the phrase the request
// itself calls for and returns that phrase, the one audited. A request that is
// not critical needs none and records none.
func checkConfirmation(need plugin.Confirmation, typed, action string) (string, error) {
	if !need.Required {
		return "", nil
	}
	if !need.Matches(typed) {
		return "", &confirmationError{prompt: confirmPrompt{
			Expected: need.Expected, Action: action, Targets: need.Targets, Count: need.Count,
			Context: promptContextOf(need.Context), Reversible: need.Reversible,
		}}
	}
	return need.Expected, nil
}

// actionLabel names a route as people see it: the label of the first action
// that runs it, else its ID.
func actionLabel(p plugin.Plugin, routeID string) string {
	for _, a := range p.Manifest().Actions {
		if a.RouteID == routeID && a.Label != "" {
			return a.Label
		}
	}
	return routeID
}

// promptContext is one value the held dialog shows. Target marks the entry
// the phrase comes from ("param" or "field"), so the dialog names only it.
type promptContext struct {
	Name   string               `json:"name"`
	Value  string               `json:"value"`
	Target plugin.ContextTarget `json:"target,omitempty"`
}

func promptContextOf(in []plugin.ConfirmContext) []promptContext {
	out := make([]promptContext, 0, len(in))
	for _, c := range in {
		out = append(out, promptContext(c))
	}
	return out
}
