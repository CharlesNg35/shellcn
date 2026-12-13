package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/transport"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	connProbeEvent = "connection.config.probe"
	maxProbeBody   = 64 << 10
)

// errProbeUnreachable is the only failure a probe reports for the target
// itself, so the endpoint cannot be used to tell open, closed and filtered
// ports apart. The detail is logged server-side.
var errProbeUnreachable = fmt.Errorf("%w: could not reach the host, or it did not complete the protocol handshake", plugin.ErrUnavailable)

type probeRequest struct {
	Field        string         `json:"field"`
	Transport    string         `json:"transport"`
	ConnectionID string         `json:"connectionId"`
	Config       map[string]any `json:"config"`
}

// handleProbeConfig runs a plugin field probe for a connection being created or
// edited, e.g. fetching an SSH host key for the user to confirm and pin.
func (s *Server) handleProbeConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	protocol := chi.URLParam(r, "name")
	var req probeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProbeBody)).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	params := map[string]string{"protocol": protocol, "field": req.Field, "transport": req.Transport}
	record := func(result models.AuditResult, err error) {
		s.deps.Audit.Record(ctx, audit.Event{
			User: user, Event: connProbeEvent, RouteID: connProbeEvent, ConnectionID: req.ConnectionID,
			Risk: string(plugin.RiskSafe), Result: result, Params: params, Err: err,
		})
	}
	if err := s.authorizeProbe(r, user, protocol, req.ConnectionID, req.Field); err != nil {
		record(models.AuditDenied, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	if s.probeLimiter != nil && !s.probeLimiter.allow(user.ID) {
		record(models.AuditDenied, errProbeRateLimited)
		writeJSON(w, http.StatusTooManyRequests, errorEnvelope{Error: "too many probes; try again in a minute"})
		return
	}
	if s.deps.Connector == nil {
		writeError(w, s.deps.Logger, plugin.ErrNotSupported)
		return
	}
	res, target, err := s.deps.Connector.Probe(ctx, service.ProbeInput{
		Protocol: protocol, Transport: req.Transport, ConnectionID: req.ConnectionID,
		Field: req.Field, Config: req.Config,
	})
	for k, v := range target {
		params[k] = v
	}
	if err != nil {
		record(models.AuditError, err)
		writeError(w, s.deps.Logger, s.probeError(err))
		return
	}
	record(models.AuditAllowed, nil)
	writeJSON(w, http.StatusOK, res)
}

var errProbeRateLimited = errors.New("probe rate limit exceeded")

// probeError keeps the errors the user can act on (field validation, an
// offline agent) and collapses every target-side failure into one message.
func (s *Server) probeError(err error) error {
	switch {
	case errors.Is(err, plugin.ErrInvalidInput), errors.Is(err, plugin.ErrForbidden),
		errors.Is(err, plugin.ErrNotFound), errors.Is(err, transport.ErrAgentUnavailable):
		return err
	}
	s.deps.Logger.Info("config probe failed", "err", err)
	return errProbeUnreachable
}

// authorizeProbe lets the connection's owner, or anyone who may create one,
// probe a field. An admin-only field is probed only by an administrator, who
// may also probe it on a connection shared with them.
func (s *Server) authorizeProbe(r *http.Request, user models.User, protocol, connID, field string) error {
	adminOnly := s.deps.Connections.IsAdminOnlyField(protocol, field)
	if adminOnly && !user.HasRole(models.RoleAdmin) {
		return plugin.ErrForbidden
	}
	if connID == "" {
		if !canCreate(user) {
			return plugin.ErrForbidden
		}
		return s.checkProtocolAvailable(r.Context(), user, protocol)
	}
	conn, err := s.deps.Store.Connections.Get(r.Context(), connID)
	if err != nil {
		return err
	}
	if conn.Protocol != protocol {
		return plugin.ErrForbidden
	}
	if s.canAdminConnection(user, conn) || (adminOnly && s.canAdminSettings(r.Context(), user, conn)) {
		return nil
	}
	return plugin.ErrForbidden
}
