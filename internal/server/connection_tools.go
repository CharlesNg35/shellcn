package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/connerr"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/transport"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	connTestEvent      = "connection.test"
	connDuplicateEvent = "connection.duplicate"
	connFavoriteEvent  = "connection.favorite"
	connTestTimeout    = 15 * time.Second
	maxConnTestBody    = 256 << 10
)

// connTestTargetKeys are the non-secret config keys that name the endpoint a
// test dialled; they are the only config values recorded in the audit log.
var connTestTargetKeys = []string{"host", "hostname", "port", "address", "url", "endpoint", "server", "database"}

type connectionTestRequest struct {
	Name                string             `json:"name"`
	Protocol            string             `json:"protocol"`
	Transport           string             `json:"transport"`
	ConnectionID        string             `json:"connectionId"`
	Config              map[string]any     `json:"config"`
	PreserveCredentials []string           `json:"preserveCredentials"`
	Environment         models.Environment `json:"environment"`
}

type connectionTestResult struct {
	OK        bool          `json:"ok"`
	LatencyMs int64         `json:"latencyMs,omitempty"`
	Cause     connerr.Cause `json:"cause,omitempty"`
	Message   string        `json:"message,omitempty"`
	// Trust is set when the target is reachable but its identity is not
	// pinned yet; the user trusts it from the connect screen.
	Trust *plugin.TrustChallenge `json:"trust,omitempty"`
}

// handleTestConnection opens a throwaway session for an unsaved (or edited)
// connection config and reports whether the target accepted it. Nothing is
// stored: secrets typed into the form live only for the duration of the test.
func (s *Server) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	var req connectionTestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxConnTestBody)).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	params := map[string]string{"protocol": req.Protocol, "transport": req.Transport}
	record := func(result models.AuditResult, err error) {
		s.deps.Audit.Record(ctx, audit.Event{
			User: user, Event: connTestEvent, RouteID: connTestEvent, ConnectionID: req.ConnectionID,
			Risk: string(plugin.RiskSafe), Result: result, Params: params, Err: err,
		})
	}
	if err := s.authorizeProbe(r, user, req.Protocol, req.ConnectionID); err != nil {
		record(models.AuditDenied, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	if !s.testLimiter.allow(user.ID) {
		record(models.AuditDenied, errTestRateLimited)
		writeJSON(w, http.StatusTooManyRequests, errorEnvelope{Error: "too many connection tests; try again in a minute"})
		return
	}
	draft, err := s.draftConnection(ctx, user, req)
	if err != nil {
		record(models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	for _, key := range connTestTargetKeys {
		if v, ok := draft.Config[key]; ok && v != nil && fmt.Sprint(v) != "" {
			params[key] = redactURL(fmt.Sprint(v))
		}
	}
	cfg, plg, err := s.deps.Connector.Build(ctx, user, draft)
	if err != nil && !isTargetFailure(err) {
		record(models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	res, err := s.runConnectionTest(ctx, draft.Protocol, err, func(ctx context.Context) error {
		sess, err := plg.Connect(ctx, cfg)
		if err != nil {
			return err
		}
		defer func() { _ = sess.Close() }()
		return sess.HealthCheck(ctx)
	})
	if err != nil {
		record(models.AuditError, err)
		writeJSON(w, http.StatusOK, res)
		return
	}
	record(models.AuditAllowed, nil)
	writeJSON(w, http.StatusOK, res)
}

var errTestRateLimited = errors.New("connection test rate limit exceeded")

func (s *Server) draftConnection(ctx context.Context, user models.User, req connectionTestRequest) (models.Connection, error) {
	name := req.Name
	if name == "" {
		name = "Connection test"
	}
	in := service.ConnectionInput{
		Name: name, Protocol: req.Protocol, Transport: req.Transport, Config: req.Config,
		ActorID: user.ID, PreserveCredentials: req.PreserveCredentials, Environment: req.Environment,
	}
	if req.ConnectionID == "" {
		return s.deps.Connections.Draft(ctx, user.ID, nil, in)
	}
	existing, err := s.deps.Store.Connections.Get(ctx, req.ConnectionID)
	if err != nil {
		return models.Connection{}, err
	}
	return s.deps.Connections.Draft(ctx, existing.OwnerID, &existing, in)
}

// isTargetFailure reports whether a connection build error is about reaching
// the target (an offline agent) rather than a request the user must fix.
func isTargetFailure(err error) bool {
	return errors.Is(err, transport.ErrAgentUnavailable) || errors.Is(err, plugin.ErrUnavailable)
}

// runConnectionTest times connect, health-checks and closes. A returned error
// is a target-side failure, already summarised in the result.
func (s *Server) runConnectionTest(ctx context.Context, protocol string, buildErr error, connect func(context.Context) error) (connectionTestResult, error) {
	ctx, cancel := context.WithTimeout(ctx, connTestTimeout)
	defer cancel()
	started := time.Now()
	err := buildErr
	if err == nil {
		err = connect(ctx)
	}
	if err != nil {
		s.deps.Logger.Info("connection test failed", "protocol", protocol, "err", err)
		res := connectionTestResult{
			OK: false, Cause: connerr.Classify(err), Message: connerr.Clean(cleanAgentError(err).Error()),
		}
		var untrusted *plugin.UntrustedError
		if errors.As(err, &untrusted) {
			challenge := untrusted.Challenge
			res.Trust = &challenge
		}
		return res, err
	}
	return connectionTestResult{OK: true, LatencyMs: time.Since(started).Milliseconds()}, nil
}

// handleDuplicateConnection copies a connection the user administers into a
// new one they own.
func (s *Server) handleDuplicateConnection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	src, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !canCreate(user) || !s.canAdminConnection(user, src) {
		s.auditConnEvent(ctx, user, src.ID, connDuplicateEvent, plugin.RiskWrite, models.AuditDenied, plugin.ErrForbidden)
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}
	if err := s.checkProtocolAvailable(ctx, user, src.Protocol); err != nil {
		s.auditConnEvent(ctx, user, src.ID, connDuplicateEvent, plugin.RiskWrite, models.AuditDenied, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	conn, err := s.deps.Connections.Duplicate(ctx, user.ID, src)
	if err != nil {
		s.auditConnEvent(ctx, user, src.ID, connDuplicateEvent, plugin.RiskWrite, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	s.auditConnEvent(ctx, user, conn.ID, connDuplicateEvent, plugin.RiskWrite, models.AuditAllowed, nil)
	writeJSON(w, http.StatusCreated, s.connectionSummary(ctx, user, conn))
}

type favoriteRequest struct {
	Favorite bool `json:"favorite"`
}

// handleSetConnectionFavorite stars or unstars a connection for the current
// user only.
func (s *Server) handleSetConnectionFavorite(w http.ResponseWriter, r *http.Request) {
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
	var req favoriteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	if err := s.deps.Store.ConnectionPlacements.SetFavorite(ctx, user.ID, conn.ID, req.Favorite); err != nil {
		s.auditConnEvent(ctx, user, conn.ID, connFavoriteEvent, plugin.RiskSafe, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	s.auditConnEvent(ctx, user, conn.ID, connFavoriteEvent, plugin.RiskSafe, models.AuditAllowed, nil)
	writeJSON(w, http.StatusOK, favoriteRequest{Favorite: req.Favorite})
}

// redactURL hides the password of a URL-shaped config value
// ("https://user:secret@host/") before it is written to the audit log.
func redactURL(v string) string {
	if !strings.Contains(v, "://") {
		return v
	}
	u, err := url.Parse(v)
	if err != nil {
		return "[unparseable url]"
	}
	return u.Redacted()
}
