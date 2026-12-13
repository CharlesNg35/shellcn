package plugin

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// httpStatuses is the one mapping between typed errors and HTTP statuses:
// the gateway answers the browser with it and plugins read upstream statuses
// through it. Order matters: an error is reported with its first match, and a
// status decodes to the first error listed for it.
var httpStatuses = []struct {
	status int
	err    error
}{
	{http.StatusBadRequest, ErrInvalidInput},
	{http.StatusUnauthorized, ErrUnauthorized},
	{http.StatusForbidden, ErrForbidden},
	{http.StatusNotFound, ErrNotFound},
	{http.StatusConflict, ErrConflict},
	{http.StatusConflict, ErrAlreadyExists},
	{http.StatusServiceUnavailable, ErrUnavailable},
	{http.StatusNotImplemented, ErrNotSupported},
	{http.StatusRequestEntityTooLarge, ErrTooLarge},
}

// upstreamStatuses are the statuses an upstream uses where the gateway would
// answer with another one of the same meaning.
var upstreamStatuses = map[int]error{
	http.StatusUnprocessableEntity: ErrInvalidInput,
	http.StatusMethodNotAllowed:    ErrNotSupported,
	http.StatusGone:                ErrNotFound,
	http.StatusTooManyRequests:     ErrUnavailable,
	http.StatusPreconditionFailed:  ErrConflict,
}

// HTTPStatusFor is the HTTP status the gateway answers a typed error with.
func HTTPStatusFor(err error) (int, bool) {
	for _, s := range httpStatuses {
		if errors.Is(err, s.err) {
			return s.status, true
		}
	}
	return 0, false
}

// ErrorForHTTPStatus wraps message (the status text when blank) in the typed
// error an upstream's HTTP status means, so the browser gets the matching
// status back. overrides add or replace statuses for one upstream.
//
// A 2xx and 304 Not Modified are no error: it returns nil, so a caller may
// pass every response through it (`if err := ErrorForHTTPStatus(...); err !=
// nil`). Another 3xx is an unexpected redirect (often to a login page), and
// an unmapped status is ErrUnavailable naming it; a client that follows
// redirects never passes a 3xx here. ServiceErrorForHTTPStatus names the
// service in those messages.
func ErrorForHTTPStatus(status int, message string, overrides map[int]error) error {
	return ServiceErrorForHTTPStatus("upstream", status, message, overrides)
}

// ServiceErrorForHTTPStatus is ErrorForHTTPStatus naming the service that
// answered ("Vault returned 502: Bad Gateway") instead of "upstream".
func ServiceErrorForHTTPStatus(service string, status int, message string, overrides map[int]error) error {
	if (status >= 200 && status < 300) || status == http.StatusNotModified {
		return nil
	}
	service = cmp.Or(strings.TrimSpace(service), "upstream")
	if status >= 300 && status < 400 {
		if sentinel := errorForStatus(status, overrides); sentinel != nil {
			return fmt.Errorf("%w: %s", sentinel, cmp.Or(message, http.StatusText(status)))
		}
		return fmt.Errorf("%w: %s answered with an unexpected redirect (%d)", ErrUnavailable, service, status)
	}
	if message == "" {
		message = http.StatusText(status)
	}
	if sentinel := errorForStatus(status, overrides); sentinel != nil {
		return fmt.Errorf("%w: %s", sentinel, message)
	}
	return fmt.Errorf("%w: %s returned %d: %s", ErrUnavailable, service, status, message)
}

func errorForStatus(status int, overrides map[int]error) error {
	if err, ok := overrides[status]; ok {
		return err
	}
	for _, s := range httpStatuses {
		if s.status == status {
			return s.err
		}
	}
	return upstreamStatuses[status]
}
