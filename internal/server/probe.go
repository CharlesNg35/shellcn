package server

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const connProbeEvent = "connection.config.probe"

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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	if err := s.authorizeProbe(r, user, protocol, req.ConnectionID); err != nil {
		s.auditConnEvent(ctx, user, req.ConnectionID, connProbeEvent, plugin.RiskWrite, models.AuditDenied, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	if s.deps.Connector == nil {
		writeError(w, s.deps.Logger, plugin.ErrNotSupported)
		return
	}
	res, err := s.deps.Connector.Probe(ctx, service.ProbeInput{
		Protocol: protocol, Transport: req.Transport, ConnectionID: req.ConnectionID,
		Field: req.Field, Config: req.Config,
	})
	if err != nil {
		s.auditConnEvent(ctx, user, req.ConnectionID, connProbeEvent, plugin.RiskWrite, models.AuditError, err)
		writeError(w, s.deps.Logger, cleanAgentError(err))
		return
	}
	s.auditConnEvent(ctx, user, req.ConnectionID, connProbeEvent, plugin.RiskWrite, models.AuditAllowed, nil)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) authorizeProbe(r *http.Request, user models.User, protocol, connID string) error {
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
	if !s.canAdminConnection(user, conn) || conn.Protocol != protocol {
		return plugin.ErrForbidden
	}
	return nil
}
