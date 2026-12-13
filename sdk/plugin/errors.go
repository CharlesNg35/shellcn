package plugin

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors a handler or the core may return; the server boundary
// normalizes these to HTTP status codes.
var (
	ErrInvalidInput  = errors.New("invalid input")
	ErrNotFound      = errors.New("not found")
	ErrUnauthorized  = errors.New("unauthorized")
	ErrForbidden     = errors.New("forbidden")
	ErrConflict      = errors.New("conflict")
	ErrUnavailable   = errors.New("unavailable")
	ErrNotSupported  = errors.New("not supported")
	ErrAlreadyExists = errors.New("already exists")
	ErrTooLarge      = errors.New("too large")

	// ErrAgentUnavailable is ErrUnavailable because the connection's agent
	// tunnel is down, so the user is told to start the agent rather than to
	// check the target.
	ErrAgentUnavailable = fmt.Errorf("%w: agent tunnel down", ErrUnavailable)
)

// classifyingSentinels prefix a message that already says what went wrong
// (a driver's or server's own text). The others ("not found", "already
// exists", "conflict", "not supported") often precede a bare noun such as
// `protocol "x"` and carry the meaning, so they stay.
var classifyingSentinels = []error{
	ErrInvalidInput, ErrUnauthorized, ErrForbidden, ErrUnavailable, ErrTooLarge,
}

// UserMessage is an error's text for people: the "unavailable: " style
// prefixes a wrapped sentinel adds are internal classification, not part of
// the message. A bare sentinel keeps its own text.
func UserMessage(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for trimmed := true; trimmed; {
		trimmed = false
		for _, s := range classifyingSentinels {
			prefix := s.Error() + ": "
			if strings.HasPrefix(msg, prefix) && len(msg) > len(prefix) && errors.Is(err, s) {
				msg = msg[len(prefix):]
				trimmed = true
			}
		}
	}
	return msg
}
