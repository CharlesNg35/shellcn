package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/connerr"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/policy"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/internal/transport"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const statusClientClosedRequest = 499

type errorEnvelope struct {
	Error  string              `json:"error"`
	Fields []plugin.FieldError `json:"fields,omitempty"`
	Cause  connerr.Cause       `json:"cause,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// statusFor maps a sentinel error to an HTTP status (the boundary normalization).
func statusFor(err error) int {
	switch {
	case errors.Is(err, context.Canceled):
		return statusClientClosedRequest
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout
	}
	if status, ok := plugin.HTTPStatusFor(err); ok {
		return status
	}
	switch {
	case errors.Is(err, models.ErrInvalidInput):
		return http.StatusBadRequest
	case errors.Is(err, auth.ErrInvalidCredentials):
		return http.StatusUnauthorized
	case errors.Is(err, policy.ErrForbidden), errors.Is(err, models.ErrForbidden), errors.Is(err, auth.ErrAccountDisabled):
		return http.StatusForbidden
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, models.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, session.ErrSessionLimit), errors.Is(err, session.ErrChannelLimit):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// cleanAgentError replaces a noisy tunnel dial failure (internal URL +
// "session shutdown") with a clear, client-safe message, and drops the
// gateway's own resolver address from a failed name lookup.
func cleanAgentError(err error) error {
	if errors.Is(err, transport.ErrAgentUnavailable) {
		return fmt.Errorf("%w: %s", plugin.ErrUnavailable, plugin.AgentOfflineMessage)
	}
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.Server != "" {
		safe := "lookup " + dns.Name + ": " + dns.Err
		return &rewordedError{msg: strings.Replace(err.Error(), dns.Error(), safe, 1), err: err}
	}
	return err
}

// rewordedError shows a cleaned message while keeping the original chain for
// errors.Is and errors.As.
type rewordedError struct {
	msg string
	err error
}

func (e *rewordedError) Error() string { return e.msg }
func (e *rewordedError) Unwrap() error { return e.err }

// userMessage is the one wording of an error shown to people, whether it ends
// a request or closes a stream.
func userMessage(err error) string {
	return plugin.UserMessage(cleanAgentError(err))
}

// writeError normalizes any error to a JSON envelope + status. Genuine server
// faults (500/502/504) are logged and their detail hidden; the deliberate,
// client-actionable states — 503 (unavailable) and 501 (not supported) — carry
// their message through, since it tells the user what to do, not a server fault.
func writeError(w http.ResponseWriter, log *slog.Logger, err error) {
	msg := userMessage(err)
	err = cleanAgentError(err)
	status := statusFor(err)
	if !plugin.ExposesStatus(status) {
		if log != nil {
			log.Error("request failed", "err", err)
		}
		msg = http.StatusText(status)
	}
	env := errorEnvelope{Error: msg}
	switch status {
	case http.StatusBadRequest:
		env.Fields = plugin.FieldErrorsFrom(err)
	case http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		env.Cause = connerr.Classify(err)
	}
	writeJSON(w, status, env)
}

func writeAuthRequired(w http.ResponseWriter, log *slog.Logger, err error) {
	w.Header().Set("X-ShellCN-Auth", "required")
	writeError(w, log, err)
}
