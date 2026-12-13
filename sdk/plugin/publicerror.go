package plugin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
)

// ExposesStatus reports whether an error answered with this HTTP status may
// show its own message: client errors, 501 and 503 do; any other 5xx is
// internal and shows only its status text and a ref.
func ExposesStatus(status int) bool {
	return status < 500 || status == http.StatusServiceUnavailable || status == http.StatusNotImplemented
}

// PublicError is the text a client may see for err, by the gateway's rule
// for HTTP and stream answers. A typed error whose status exposes it, or one
// own reports as the backend's own answer (a database's syntax error), reads
// as UserMessage, as does a request held for confirmation. Anything else is internal: the text is the status and a new
// ref, and the caller audits the real error under that ref.
func PublicError(err error, own func(error) bool) (message, ref string) {
	status := errorStatus(err)
	if ExposesStatus(status) || errors.Is(err, ErrNeedsConfirmation) || (own != nil && own(err)) {
		return UserMessage(err), ""
	}
	ref = newErrorRef()
	return http.StatusText(status) + " (ref " + ref + ")", ref
}

func errorStatus(err error) int {
	status, classified := HTTPStatusFor(err)
	switch {
	case errors.Is(err, context.Canceled):
		if classified {
			return status
		}
		return 499
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout
	case classified:
		return status
	}
	return http.StatusInternalServerError
}

func newErrorRef() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
