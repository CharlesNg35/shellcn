package server

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

var errTicketRetry = fmt.Errorf("%w: the stream ticket could not be verified, retry", plugin.ErrUnavailable)

// rejectTicket answers a failed ticket redemption: a store fault is a
// retryable 503 audited as an error (and logged), anything else a 401 audited
// as a denial that leaks no detail.
func (s *Server) rejectTicket(w http.ResponseWriter, err error, audit func(models.AuditResult, error)) {
	reply, outcome := plugin.ErrUnauthorized, models.AuditDenied
	if errors.Is(err, auth.ErrTicketUnavailable) {
		if s.deps.Logger != nil {
			s.deps.Logger.Warn("ticket redeem failed", "err", err)
		}
		reply, outcome = errTicketRetry, models.AuditError
	}
	if audit != nil {
		audit(outcome, err)
	}
	writeError(w, s.deps.Logger, reply)
}
