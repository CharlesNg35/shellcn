package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/connerr"
	"github.com/charlesng35/shellcn/internal/livelease"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	connCreateEvent            = "connection.create"
	connUpdateEvent            = "connection.update"
	connDeleteEvent            = "connection.delete"
	connSessionDisconnectEvent = "connection.session.disconnect"
	connFolderCreateEvent      = "connection_folder.create"
	connFolderUpdateEvent      = "connection_folder.update"
	connFolderDeleteEvent      = "connection_folder.delete"
	connLayoutUpdateEvent      = "connection_layout.update"
)

// Surfaced on a connection to drive the sidebar dot. The "connected" (green)
// state is client-side; the server only reports an agent with no live tunnel.
const connStatusOffline = "offline"

type connectionWriteRequest struct {
	Name                string             `json:"name"`
	Protocol            string             `json:"protocol"`
	Transport           string             `json:"transport"`
	Config              map[string]any     `json:"config"`
	PreserveCredentials []string           `json:"preserveCredentials"`
	Recording           map[string]string  `json:"recording"`
	AIMode              models.AIMode      `json:"aiMode"`
	AIAllowDestructive  bool               `json:"aiAllowDestructive"`
	AIAutoApprove       bool               `json:"aiAutoApprove"`
	Environment         models.Environment `json:"environment"`
	// Version is the connection version the editor loaded, for updates.
	Version *int64 `json:"version"`
}

type connectionSessionDTO struct {
	State           string                 `json:"state"`
	Reason          string                 `json:"reason,omitempty"`
	Cause           connerr.Cause          `json:"cause,omitempty"`
	Trust           *plugin.TrustChallenge `json:"trust,omitempty"`
	Channels        int                    `json:"channels"`
	Streams         int                    `json:"streams"`
	LastSeen        string                 `json:"lastSeen,omitempty"`
	LastHealthCheck string                 `json:"lastHealthCheck,omitempty"`
	IdleExpiresIn   int64                  `json:"idleExpiresIn,omitempty"`
	BlockedRoutes   map[string]string      `json:"blockedRoutes,omitempty"`
}

// toConnectionDTO projects a stored connection for the client.
func (s *Server) toConnectionDTO(c models.Connection) connectionDTO {
	dto := connectionDTO{
		ID: c.ID, Name: c.Name, Protocol: c.Protocol,
		Transport: c.Transport, Recording: c.Recording,
		AIMode: c.AIMode, AIAllowDestructive: c.AIAllowDestructive,
		AIAutoApprove: c.AIAutoApprove, Environment: c.Environment,
	}
	// A direct transport is always dialable on demand; an agent transport is
	// reachable only while its tunnel is registered. `online` gates the enroll
	// panel; an offline agent surfaces a red dot (the green "connected" state is
	// tracked client-side, since a pooled session has no protocol-agnostic mark).
	dto.Online = true
	if dto.Transport == string(plugin.TransportAgent) {
		dto.Online = s.agentReachable(context.Background(), c.ID)
	}
	if !dto.Online {
		dto.Status = connStatusOffline
	}
	if m, ok := s.deps.Plugins.Manifest(c.Protocol); ok {
		icon := m.Icon
		dto.Icon = &icon
		configWithDefaults := m.Config.ValuesWithDefaults(c.Config)
		context := map[string]any{
			plugin.SchemaContextProtocol:  c.Protocol,
			plugin.SchemaContextTransport: c.Transport,
		}
		dto.Config = m.Config.VisibleValues(configWithDefaults, context)
	}
	return dto
}

// tunnelRegistered reports whether an agent tunnel is currently live for a
// connection — the authoritative source of agent reachability.
func (s *Server) tunnelRegistered(connID string) bool {
	if s.deps.Tunnels == nil {
		return false
	}
	_, ok := s.deps.Tunnels.Dialer(connID)
	return ok
}

func (s *Server) agentReachable(ctx context.Context, connID string) bool {
	if s.tunnelRegistered(connID) {
		return true
	}
	if s.deps.Leases == nil {
		return false
	}
	_, ok, err := s.deps.Leases.Get(ctx, livelease.AgentLeaseKey(connID))
	return err == nil && ok
}

func (s *Server) auditConnEvent(ctx context.Context, user models.User, connID, event string, risk plugin.RiskLevel, result models.AuditResult, err error) {
	s.deps.Audit.Record(ctx, audit.Event{
		User: user, Event: event, ConnectionID: connID, RouteID: event,
		Risk: string(risk), Result: result, Err: err,
	})
}

// auditConnChange records an allowed connection write; a change to an
// admin-only setting is recorded with its old and new value, at the
// privileged risk level, since it widens what the connection reaches.
func (s *Server) auditConnChange(ctx context.Context, user models.User, connID, event string, adminOnly []string, params ...string) {
	ev := audit.Event{
		User: user, Event: event, ConnectionID: connID, RouteID: event,
		Risk: string(plugin.RiskWrite), Result: models.AuditAllowed, Params: map[string]string{},
	}
	for i := 0; i+1 < len(params); i += 2 {
		ev.Params[params[i]] = params[i+1]
	}
	if len(adminOnly) > 0 {
		ev.Risk = string(plugin.RiskPrivileged)
		ev.Params["admin_only_changes"] = strings.Join(adminOnly, "; ")
	}
	s.deps.Audit.Record(ctx, ev)
}

func (s *Server) adminOnlyChanges(protocol string, before, after map[string]any) []string {
	m, ok := s.deps.Plugins.Manifest(protocol)
	if !ok {
		return nil
	}
	return service.AdminOnlyChanges(m.Config, before, after)
}

func (s *Server) handleCreateConnection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	if !canCreate(user) {
		s.auditConnEvent(ctx, user, "", connCreateEvent, plugin.RiskWrite, models.AuditDenied, plugin.ErrForbidden)
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}

	var req connectionWriteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	if err := s.checkProtocolAvailable(ctx, user, req.Protocol); err != nil {
		s.auditConnEvent(ctx, user, "", connCreateEvent, plugin.RiskWrite, models.AuditDenied, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	conn, err := s.deps.Connections.Create(ctx, user.ID, service.ConnectionInput{
		Name: req.Name, Protocol: req.Protocol, Transport: req.Transport,
		Config: req.Config, ActorID: user.ID, ActorIsAdmin: user.HasRole(models.RoleAdmin),
		Recording: req.Recording,
		AIMode:    req.AIMode, AIAllowDestructive: req.AIAllowDestructive,
		AIAutoApprove: req.AIAutoApprove, Environment: req.Environment,
	})
	if err != nil {
		s.auditConnEvent(ctx, user, "", connCreateEvent, plugin.RiskWrite, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	s.auditConnChange(ctx, user, conn.ID, connCreateEvent, s.adminOnlyChanges(conn.Protocol, nil, conn.Config))
	writeJSON(w, http.StatusCreated, s.connectionSummary(ctx, user, conn))
}

func (s *Server) handleConnectionDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !s.canAdminConnection(user, conn) {
		if s.canAdminSettings(ctx, user, conn) {
			writeJSON(w, http.StatusOK, s.deps.Connections.AdminSettingsDetail(conn))
			return
		}
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}
	writeJSON(w, http.StatusOK, s.deps.Connections.Detail(ctx, user.ID, conn))
}

// canAdminSettings reports whether user may change the admin-only settings
// of a connection they do not own: an administrator who can see it.
func (s *Server) canAdminSettings(ctx context.Context, user models.User, conn models.Connection) bool {
	return user.HasRole(models.RoleAdmin) && s.canAccessConnection(ctx, user, conn) &&
		s.deps.Connections.HasAdminOnly(conn.Protocol)
}

// updateAdminSettings applies an administrator's change to the admin-only
// settings of another user's connection. The request may carry the
// connection's name and config; any other change is refused.
func (s *Server) updateAdminSettings(w http.ResponseWriter, r *http.Request, user models.User, conn models.Connection) {
	ctx := r.Context()
	var req map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	var config map[string]any
	var version *int64
	if raw, ok := req["version"]; !ok || json.Unmarshal(raw, &version) != nil || version == nil {
		writeError(w, s.deps.Logger, errVersionRequired)
		return
	}
	refused := false
	for key, raw := range req {
		switch key {
		case "config":
			refused = refused || json.Unmarshal(raw, &config) != nil
		case "version":
		case "name":
			var name string
			refused = refused || json.Unmarshal(raw, &name) != nil || name != conn.Name
		default:
			refused = true
		}
	}
	err := service.ErrOnlyAdminSettings()
	if staleErr := service.CheckVersion(conn, version); staleErr != nil {
		refused, err = true, staleErr
	}
	updated, changed := conn, false
	if !refused {
		updated, changed, err = s.deps.Connections.UpdateAdminSettings(ctx, conn, config, version)
	}
	if err != nil {
		result := models.AuditError
		if errors.Is(err, plugin.ErrForbidden) {
			result = models.AuditDenied
		}
		s.auditConnEvent(ctx, user, conn.ID, connUpdateEvent, plugin.RiskPrivileged, result, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	if changed {
		s.deps.Sessions.CloseConnection(conn.ID)
		s.auditConnChange(ctx, user, conn.ID, connUpdateEvent, s.adminOnlyChanges(conn.Protocol, conn.Config, updated.Config), "owner", conn.OwnerID)
	}
	writeJSON(w, http.StatusOK, s.deps.Connections.AdminSettingsDetail(updated))
}

// errVersionRequired refuses a save that does not say which version of the
// connection it was made from, so it can never silently overwrite a newer one.
var errVersionRequired = plugin.Explain(plugin.ErrInvalidInput, "Send the version of the connection you loaded (its detail's version) with every save.")

func (s *Server) handleUpdateConnection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !s.canAdminConnection(user, conn) {
		if s.canAdminSettings(ctx, user, conn) {
			s.updateAdminSettings(w, r, user, conn)
			return
		}
		s.auditConnEvent(ctx, user, conn.ID, connUpdateEvent, plugin.RiskWrite, models.AuditDenied, plugin.ErrForbidden)
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}

	var req connectionWriteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	if req.Version == nil {
		writeError(w, s.deps.Logger, errVersionRequired)
		return
	}
	updated, err := s.deps.Connections.Update(ctx, conn, service.ConnectionInput{
		Name: req.Name, Transport: req.Transport, Config: req.Config,
		ActorID: user.ID, ActorIsAdmin: user.HasRole(models.RoleAdmin),
		PreserveCredentials: req.PreserveCredentials,
		Recording:           req.Recording,
		AIMode:              req.AIMode, AIAllowDestructive: req.AIAllowDestructive,
		AIAutoApprove: req.AIAutoApprove, Environment: req.Environment,
		Version: req.Version,
	})
	if err != nil {
		s.auditConnEvent(ctx, user, conn.ID, connUpdateEvent, plugin.RiskWrite, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	s.recheckConnection(ctx, conn.ID)
	s.deps.Sessions.CloseConnection(conn.ID)
	s.auditConnChange(ctx, user, conn.ID, connUpdateEvent, s.adminOnlyChanges(conn.Protocol, conn.Config, updated.Config))
	detail := s.deps.Connections.Detail(ctx, user.ID, updated)
	cleared := s.deps.Connections.ClearedAdminSettings(conn.Protocol, conn.Config, req.Config, updated.Config)
	detail.AdminSettingsCleared = s.deps.Connections.AdminSettingLabels(conn.Protocol, cleared)
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDeleteConnection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !s.canAdminConnection(user, conn) {
		s.auditConnEvent(ctx, user, conn.ID, connDeleteEvent, plugin.RiskDestructive, models.AuditDenied, plugin.ErrForbidden)
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}
	if err := s.deps.Connections.Delete(ctx, conn.ID); err != nil {
		s.auditConnEvent(ctx, user, conn.ID, connDeleteEvent, plugin.RiskDestructive, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	s.cleanupConnectionDependents(ctx, conn.ID)
	s.auditConnEvent(ctx, user, conn.ID, connDeleteEvent, plugin.RiskDestructive, models.AuditAllowed, nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleConnectionSessionStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !s.canAccessConnection(ctx, user, conn) {
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}
	if s.proxyIfRemoteLeaseHolder(w, r, conn, user.ID) {
		return
	}
	key := session.Key{ConnectionID: conn.ID, ActorScope: user.ID}
	snap, ok := s.deps.Sessions.Status(key)
	if !ok {
		writeJSON(w, http.StatusOK, connectionSessionDTO{State: "idle"})
		return
	}
	writeJSON(w, http.StatusOK, s.connectionSessionDTO(snap))
}

func (s *Server) handleKeepaliveConnectionSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	res := resolved{user: user, conn: conn, route: plugin.Route{
		ID: "connection.session.keepalive", Permission: "connection.use", Risk: plugin.RiskSafe, AuditEvent: "connection.session.keepalive",
	}}
	if err := s.authorize(ctx, user, conn, res.route); err != nil {
		s.auditEvent(ctx, res, models.AuditDenied, err)
		s.incAuthzFailure(err)
		writeError(w, s.deps.Logger, err)
		return
	}
	if s.proxyIfRemoteLeaseHolder(w, r, conn, user.ID) {
		return
	}
	handle, err := s.acquireSession(ctx, res)
	if err != nil {
		if snap, ok := s.deps.Sessions.Status(session.Key{ConnectionID: conn.ID, ActorScope: user.ID}); ok {
			s.recordHealth(ctx, user.ID, snap)
			writeJSON(w, http.StatusOK, s.connectionSessionDTO(snap))
			return
		}
		writeError(w, s.deps.Logger, err)
		return
	}
	snap := handle.Snapshot()
	s.recordHealth(ctx, user.ID, snap)
	writeJSON(w, http.StatusOK, s.connectionSessionDTO(snap))
}

// recordHealth keeps the outcome of the user's session on the connection, so
// every browser of theirs shows the same health, also after a reload. The
// heartbeat repeats the same outcome, so only a change is written.
func (s *Server) recordHealth(ctx context.Context, userID string, snap session.Snapshot) {
	var health string
	var cause connerr.Cause
	switch snap.State {
	case session.StateConnected:
		health = models.ConnectionHealthOK
	case session.StateError:
		health, cause = models.ConnectionHealthError, snap.Cause
	default:
		return
	}
	key := healthKey(snap.Key.ConnectionID, userID)
	mark := health + "\x00" + string(cause)
	if prev, ok := s.health.Load(key); ok && prev == mark {
		return
	}
	if err := s.deps.Store.ConnectionPlacements.SetHealth(ctx, userID, snap.Key.ConnectionID, health, string(cause), time.Now()); err != nil {
		s.deps.Logger.Warn("record connection health", "connection", snap.Key.ConnectionID, "err", err)
		return
	}
	s.health.Store(key, mark)
}

func healthKey(connectionID, userID string) string {
	return connectionID + "\x00" + userID
}

// forgetHealth drops a deleted connection from the write-dedupe cache.
func (s *Server) forgetHealth(connectionID string) {
	prefix := healthKey(connectionID, "")
	s.health.Range(func(key, _ any) bool {
		if strings.HasPrefix(key.(string), prefix) {
			s.health.Delete(key)
		}
		return true
	})
}

func (s *Server) connectionSessionDTO(snap session.Snapshot) connectionSessionDTO {
	dto := connectionSessionDTO{
		State: string(snap.State), Reason: snap.Reason, Trust: snap.Trust,
		Channels: snap.Channels, Streams: snap.Streams,
		LastSeen:      snap.LastUsed.UTC().Format(time.RFC3339),
		BlockedRoutes: snap.BlockedRoutes,
	}
	if snap.State == session.StateError {
		dto.Cause = snap.Cause
	}
	if !snap.LastHealthCheck.IsZero() {
		dto.LastHealthCheck = snap.LastHealthCheck.UTC().Format(time.RFC3339)
	}
	if snap.State != session.StateError && snap.Channels == 0 && snap.Streams == 0 {
		expires := time.Until(snap.LastUsed.Add(s.deps.Sessions.IdleTimeout()))
		if expires > 0 {
			dto.IdleExpiresIn = int64(expires.Seconds())
		}
	}
	return dto
}

func (s *Server) handleDisconnectConnectionSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !s.canAccessConnection(ctx, user, conn) {
		s.auditConnEvent(ctx, user, conn.ID, connSessionDisconnectEvent, plugin.RiskWrite, models.AuditDenied, plugin.ErrForbidden)
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}
	if s.proxyIfRemoteLeaseHolder(w, r, conn, user.ID) {
		return
	}
	s.deps.Sessions.Close(session.Key{ConnectionID: conn.ID, ActorScope: user.ID})
	s.auditConnEvent(ctx, user, conn.ID, connSessionDisconnectEvent, plugin.RiskWrite, models.AuditAllowed, nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// cleanupConnectionDependents removes the access-control state tied to a deleted
// connection so it can never be inherited by a future record: it drops any live
// agent tunnel, deletes sharing grants, and revokes outstanding enrollments.
// Best-effort — the connection is already gone, so failures are logged not fatal.
func (s *Server) cleanupConnectionDependents(ctx context.Context, connID string) {
	s.recheckConnection(ctx, connID)
	s.deps.Sessions.CloseConnection(connID)
	s.forgetHealth(connID)
	if s.deps.Tunnels != nil {
		s.deps.Tunnels.Remove(connID)
	}
	if err := s.deps.Store.DeleteConnectionData(ctx, connID); err != nil {
		s.deps.Logger.Warn("cleanup connection data failed", "connection", connID, "err", err)
	}
	if enrs, err := s.deps.Store.Enrollments.ListByConnection(ctx, connID); err == nil {
		for _, e := range enrs {
			if e.Status == models.EnrollmentPending || e.Status == models.EnrollmentOnline {
				if err := s.deps.Store.Enrollments.UpdateStatus(ctx, e.ID, models.EnrollmentRevoked); err != nil {
					s.deps.Logger.Warn("cleanup enrollment failed", "connection", connID, "enrollment", e.ID, "err", err)
				}
			}
		}
	}
}
