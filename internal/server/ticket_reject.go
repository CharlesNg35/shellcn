package server

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

var errTicketRetry = fmt.Errorf("%w: the stream ticket could not be verified, retry", plugin.ErrUnavailable)

// rejectTicket answers a failed ticket redemption: a store fault is a
// retryable 503 (logged), anything else a 401 that leaks no detail.
func (s *Server) rejectTicket(w http.ResponseWriter, err error, audit func(error)) {
	reply := plugin.ErrUnauthorized
	if errors.Is(err, auth.ErrTicketUnavailable) {
		if s.deps.Logger != nil {
			s.deps.Logger.Warn("ticket redeem failed", "err", err)
		}
		reply = errTicketRetry
	}
	if audit != nil {
		audit(err)
	}
	writeError(w, s.deps.Logger, reply)
}
