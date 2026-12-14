package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A preference is the caller's own data: nobody else, admins included, reads
// or writes it. One kept on a connection also needs the connection to still be
// usable, like query history. Values are never audited; only a real change
// leaves one row naming the key.
const (
	prefUpdateEvent = "preference.update"
	prefDeleteEvent = "preference.delete"
)

var preferenceAccessRoute = plugin.Route{ID: "connection.preferences", Permission: "connection.use", Risk: plugin.RiskSafe, AuditEvent: "connection.preferences"}

func (s *Server) preferenceScope(w http.ResponseWriter, r *http.Request) (models.User, service.PreferenceScope, bool) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	connID := chi.URLParam(r, "id")
	if connID == "" {
		return user, service.PreferenceScope{UserID: user.ID}, true
	}
	conn, err := s.deps.Store.Connections.Get(ctx, connID)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return models.User{}, service.PreferenceScope{}, false
	}
	if err := s.authorize(ctx, user, conn, preferenceAccessRoute); err != nil {
		writeError(w, s.deps.Logger, err)
		return models.User{}, service.PreferenceScope{}, false
	}
	return user, service.PreferenceScope{UserID: user.ID, ConnectionID: conn.ID}, true
}

type preferenceWriteRequest struct {
	Value json.RawMessage `json:"value"`
}

type preferenceList struct {
	Items []service.Preference `json:"items"`
}

func (s *Server) auditPreference(ctx context.Context, user models.User, sc service.PreferenceScope, event, key string, result models.AuditResult, err error) {
	s.deps.Audit.Record(ctx, audit.Event{
		User: user, Event: event, RouteID: event, ConnectionID: sc.ConnectionID, Risk: string(plugin.RiskWrite),
		Result: result, Err: err, Params: map[string]string{"key": key},
	})
}

func (s *Server) handleListPreferences(w http.ResponseWriter, r *http.Request) {
	_, sc, ok := s.preferenceScope(w, r)
	if !ok {
		return
	}
	items, err := service.ListPreferences(r.Context(), s.deps.Store.Preferences, sc, r.URL.Query().Get("prefix"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, preferenceList{Items: items})
}

func (s *Server) handleGetPreference(w http.ResponseWriter, r *http.Request) {
	_, sc, ok := s.preferenceScope(w, r)
	if !ok {
		return
	}
	p, err := service.GetPreference(r.Context(), s.deps.Store.Preferences, sc, chi.URLParam(r, "key"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handlePutPreference(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, sc, ok := s.preferenceScope(w, r)
	if !ok {
		return
	}
	key := chi.URLParam(r, "key")
	var req preferenceWriteRequest
	r.Body = http.MaxBytesReader(w, r.Body, 2*service.MaxPreferenceBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, s.deps.Logger, plugin.ErrTooLarge)
			return
		}
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	p, changed, err := service.SetPreference(ctx, s.deps.Store.Preferences, sc, key, req.Value)
	if err != nil {
		if statusFor(err) >= http.StatusInternalServerError {
			s.auditPreference(ctx, user, sc, prefUpdateEvent, key, models.AuditError, err)
		}
		writeError(w, s.deps.Logger, err)
		return
	}
	if changed {
		s.auditPreference(ctx, user, sc, prefUpdateEvent, key, models.AuditAllowed, nil)
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeletePreference(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, sc, ok := s.preferenceScope(w, r)
	if !ok {
		return
	}
	key := chi.URLParam(r, "key")
	existed, err := service.DeletePreference(ctx, s.deps.Store.Preferences, sc, key)
	if err != nil {
		if statusFor(err) >= http.StatusInternalServerError {
			s.auditPreference(ctx, user, sc, prefDeleteEvent, key, models.AuditError, err)
		}
		writeError(w, s.deps.Logger, err)
		return
	}
	if existed {
		s.auditPreference(ctx, user, sc, prefDeleteEvent, key, models.AuditAllowed, nil)
	}
	w.WriteHeader(http.StatusNoContent)
}
