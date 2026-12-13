package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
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
	params := trustAuditParams(conn.Config[snap.Trust.Field], snap.Trust)
	updated, err := s.deps.Connections.TrustServerIdentity(ctx, conn, snap.Trust.Field, snap.Trust.Value)
	if err != nil {
		s.auditTrust(ctx, user, conn.ID, params, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	s.deps.Sessions.CloseConnection(conn.ID)
	s.auditTrust(ctx, user, conn.ID, params, models.AuditAllowed, nil)
	writeJSON(w, http.StatusOK, s.deps.Connections.Detail(ctx, user.ID, updated))
}

// maxAuditPin keeps fingerprints verbatim but stores a digest of anything
// longer, such as a whole certificate, so the audit log stays readable.
const maxAuditPin = 128

func (s *Server) auditTrust(ctx context.Context, user models.User, connID string, params map[string]string, result models.AuditResult, err error) {
	s.deps.Audit.Record(ctx, audit.Event{
		User: user, Event: connTrustEvent, ConnectionID: connID, RouteID: connTrustEvent,
		Risk: string(plugin.RiskWrite), Result: result, Params: params, Err: err,
	})
}

func trustAuditParams(previous any, c *plugin.TrustChallenge) map[string]string {
	params := map[string]string{"field": c.Field, "kind": c.Kind, "new": auditPin(c.Value)}
	if old, ok := previous.(string); ok && old != "" {
		params["previous"] = auditPin(old)
	}
	return params
}

func auditPin(v string) string {
	if len(v) <= maxAuditPin {
		return v
	}
	sum := sha256.Sum256([]byte(v))
	return "sha256:" + hex.EncodeToString(sum[:])
}
