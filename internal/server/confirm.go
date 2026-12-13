package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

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

func cleanConfirmation(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// checkConfirmation is the confirmation a critical request ran with, or why
// it may not run. A request that is not critical needs none and records none.
func checkConfirmation(need plugin.Confirmation, phrase string) (string, error) {
	if !need.Required {
		return "", nil
	}
	if phrase == "" {
		return "", fmt.Errorf("%w: this operation is critical; confirm it by typing its target", errConfirmationRequired)
	}
	if need.Count > 0 && phrase != strconv.Itoa(need.Count) {
		return "", fmt.Errorf("%w: this operation acts on %d targets; confirm it by typing that number", errConfirmationRequired, need.Count)
	}
	return phrase, nil
}
