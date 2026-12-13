package plugin

import (
	"errors"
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
)

var sentinels = []error{
	ErrInvalidInput, ErrNotFound, ErrUnauthorized, ErrForbidden, ErrConflict,
	ErrUnavailable, ErrNotSupported, ErrAlreadyExists, ErrTooLarge,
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
		for _, s := range sentinels {
			prefix := s.Error() + ": "
			if strings.HasPrefix(msg, prefix) && len(msg) > len(prefix) && errors.Is(err, s) {
				msg = msg[len(prefix):]
				trimmed = true
			}
		}
	}
	return msg
}
