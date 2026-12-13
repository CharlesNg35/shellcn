package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Query history is the caller's own data, but only for a connection they may
// still use: losing access hides it too.
var queryHistoryAccessRoute = plugin.Route{ID: "connection.query_history", Permission: "connection.use", Risk: plugin.RiskSafe, AuditEvent: "connection.query_history"}

func (s *Server) queryHistoryConn(w http.ResponseWriter, r *http.Request) (models.User, models.Connection, bool) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return models.User{}, models.Connection{}, false
	}
	if err := s.authorize(ctx, user, conn, queryHistoryAccessRoute); err != nil {
		writeError(w, s.deps.Logger, err)
		return models.User{}, models.Connection{}, false
	}
	return user, conn, true
}

// decodeQueryBody caps the body above the query limit so an oversized query is
// reported as too large rather than as malformed JSON.
func decodeQueryBody(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 2*service.MaxQueryBytes)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return plugin.ErrTooLarge
		}
		return plugin.ErrInvalidInput
	}
	return nil
}

func (s *Server) handleListQueryHistory(w http.ResponseWriter, r *http.Request) {
	user, conn, ok := s.queryHistoryConn(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	page, err := s.deps.QueryHistory.List(r.Context(), user.ID, conn.ID, service.HistoryFilter{
		Scope:  q.Get("scope"),
		Search: q.Get("q"),
		Limit:  atoiDefault(q.Get("limit"), 0),
		Before: q.Get("before"),
	})
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleRecordQueryHistory(w http.ResponseWriter, r *http.Request) {
	user, conn, ok := s.queryHistoryConn(w, r)
	if !ok {
		return
	}
	var in service.RecordInput
	if err := decodeQueryBody(w, r, &in); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	item, err := s.deps.QueryHistory.Record(r.Context(), user.ID, conn.ID, in)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleClearQueryHistory(w http.ResponseWriter, r *http.Request) {
	user, conn, ok := s.queryHistoryConn(w, r)
	if !ok {
		return
	}
	if err := s.deps.QueryHistory.Clear(r.Context(), user.ID, conn.ID); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteQueryHistory(w http.ResponseWriter, r *http.Request) {
	user, conn, ok := s.queryHistoryConn(w, r)
	if !ok {
		return
	}
	if err := s.deps.QueryHistory.Delete(r.Context(), user.ID, conn.ID, chi.URLParam(r, "entryId")); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListSavedQueries(w http.ResponseWriter, r *http.Request) {
	user, conn, ok := s.queryHistoryConn(w, r)
	if !ok {
		return
	}
	list, err := s.deps.QueryHistory.ListSaved(r.Context(), user.ID, conn.ID, r.URL.Query().Get("q"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateSavedQuery(w http.ResponseWriter, r *http.Request) {
	user, conn, ok := s.queryHistoryConn(w, r)
	if !ok {
		return
	}
	var in service.SavedQueryInput
	if err := decodeQueryBody(w, r, &in); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	item, err := s.deps.QueryHistory.CreateSaved(r.Context(), user.ID, conn.ID, in)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleUpdateSavedQuery(w http.ResponseWriter, r *http.Request) {
	user, conn, ok := s.queryHistoryConn(w, r)
	if !ok {
		return
	}
	var in service.SavedQueryInput
	if err := decodeQueryBody(w, r, &in); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	item, err := s.deps.QueryHistory.UpdateSaved(r.Context(), user.ID, conn.ID, chi.URLParam(r, "queryId"), in)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteSavedQuery(w http.ResponseWriter, r *http.Request) {
	user, conn, ok := s.queryHistoryConn(w, r)
	if !ok {
		return
	}
	if err := s.deps.QueryHistory.DeleteSaved(r.Context(), user.ID, conn.ID, chi.URLParam(r, "queryId")); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
