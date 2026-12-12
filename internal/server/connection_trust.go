package server

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const connTrustEvent = "connection.trust"

type trustRequest struct {
	Value string `json:"value"`
}

// handleTrustConnectionIdentity pins the server identity from the caller's
// latest failed connect. The client echoes the value it showed the user, so a
// server that changed identity in between is not trusted silently.
func (s *Server) handleTrustConnectionIdentity(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !s.canAdminConnection(user, conn) {
		s.auditConnEvent(ctx, user, conn.ID, connTrustEvent, plugin.RiskWrite, models.AuditDenied, plugin.ErrForbidden)
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}
	var req trustRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Value == "" {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	if s.proxyIfRemoteLeaseHolder(w, r, conn, user.ID) {
		return
	}
	snap, ok := s.deps.Sessions.Status(session.Key{ConnectionID: conn.ID, ActorScope: user.ID})
	if !ok || snap.Trust == nil || snap.Trust.Value != req.Value {
		err := fmt.Errorf("%w: the server identity is no longer pending; connect again to review it", plugin.ErrConflict)
		s.auditConnEvent(ctx, user, conn.ID, connTrustEvent, plugin.RiskWrite, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	updated, err := s.deps.Connections.TrustServerIdentity(ctx, conn, snap.Trust.Field, snap.Trust.Value)
	if err != nil {
		s.auditConnEvent(ctx, user, conn.ID, connTrustEvent, plugin.RiskWrite, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	s.deps.Sessions.CloseConnection(conn.ID)
	s.auditConnEvent(ctx, user, conn.ID, connTrustEvent, plugin.RiskWrite, models.AuditAllowed, nil)
	writeJSON(w, http.StatusOK, s.deps.Connections.Detail(ctx, user.ID, updated))
}
