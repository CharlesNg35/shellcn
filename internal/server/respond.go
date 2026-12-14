package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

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
	// Confirmation describes a held critical request: the phrase to type and
	// what will run.
	Confirmation *confirmPrompt `json:"confirmation,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// statusFor maps a sentinel error to an HTTP status (the boundary normalization).
// A cancellation a plugin classified (its own session closing under
// ErrUnavailable) keeps the plugin's status; only a bare one means the client
// went away.
func statusFor(err error) int {
	status, classified := plugin.HTTPStatusFor(err)
	switch {
	case errors.Is(err, errConfirmationRequired):
		return http.StatusPreconditionRequired
	case errors.Is(err, context.Canceled):
		if classified {
			return status
		}
		return statusClientClosedRequest
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout
	case classified:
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
// "session shutdown") with a clear, client-safe message.
func cleanAgentError(err error) error {
	if errors.Is(err, transport.ErrAgentUnavailable) {
		return fmt.Errorf("%w: %s", plugin.ErrUnavailable, plugin.AgentOfflineMessage)
	}
	return err
}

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
	msg, status := clientError(err)
	err = cleanAgentError(err)
	if !plugin.ExposesStatus(status) && log != nil {
		log.Error("request failed", "err", err)
	}
	env := errorEnvelope{Error: msg}
	switch status {
	case http.StatusBadRequest:
		env.Fields = plugin.FieldErrorsFrom(err)
	case http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		env.Cause = connerr.Classify(err)
	case http.StatusPreconditionRequired:
		env.Confirmation = heldPrompt(err)
	}
	writeJSON(w, status, env)
}

// clientError is the message and status an error answers with; a server
// fault's detail stays hidden.
func clientError(err error) (string, int) {
	msg := userMessage(err)
	status := statusFor(cleanAgentError(err))
	if !plugin.ExposesStatus(status) {
		msg = http.StatusText(status)
	}
	return msg, status
}

func writeAuthRequired(w http.ResponseWriter, log *slog.Logger, err error) {
	w.Header().Set("X-ShellCN-Auth", "required")
	writeError(w, log, err)
}
