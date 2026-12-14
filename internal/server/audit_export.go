package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/export"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const auditExportEvent = "audit.export"

var (
	auditExportColumns      = []string{"time", "event", "risk", "result", "connectionId", "remoteAddr", "params"}
	adminAuditExportColumns = append(append([]string(nil), auditExportColumns...), "error")
)

// handleMyAuditExport streams the signed-in user's own activity, with the same
// filters as the activity page and without the internal error text.
func (s *Server) handleMyAuditExport(w http.ResponseWriter, r *http.Request) {
	user, _ := userFrom(r.Context())
	s.serveAuditExport(w, r, user, user, false)
}

func (s *Server) handleAdminUserAuditExport(w http.ResponseWriter, r *http.Request) {
	admin, _ := userFrom(r.Context())
	subject, err := s.deps.Users.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	s.serveAuditExport(w, r, admin, subject, true)
}

// serveAuditExport streams subject's audit rows matching the request's filters
// through the one streamed exporter. The window ends when the export starts,
// so rows written meanwhile cannot shift the offset pages.
func (s *Server) serveAuditExport(w http.ResponseWriter, r *http.Request, actor, subject models.User, withErrors bool) {
	ctx := r.Context()
	filter, err := auditFilterFromRequest(r, subject.ID, 0, 0)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if now := time.Now(); filter.Until.IsZero() || filter.Until.After(now) {
		filter.Until = now
	}
	spec := export.Spec{Format: export.Format(r.URL.Query().Get("format")), Name: "audit-" + subject.Username}
	if spec.Format == "" {
		spec.Format = export.CSV
	}
	spec.Columns = auditExportColumns
	if withErrors {
		spec.Columns = adminAuditExportColumns
	}
	if spec, err = spec.Normalize(); err != nil {
		writeError(w, s.deps.Logger, fmt.Errorf("%w: %w", plugin.ErrInvalidInput, err))
		return
	}
	// An audit export takes one of the actor's export slots, shared with
	// connection exports.
	id, ok := s.exports.reserve(actor.ID, "", auditExportEvent, "", spec, time.Now())
	if !ok {
		writeJSON(w, http.StatusTooManyRequests, errorEnvelope{Error: fmt.Sprintf("you already have %d exports running; wait for one to finish or cancel it", maxExportsPerUser)})
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if _, err := s.exports.start(id, actor.ID, "", cancel); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}

	pager := func(ctx context.Context, cursor string, limit int) ([]map[string]any, string, error) {
		offset, _ := strconv.Atoi(cursor)
		page := filter
		page.Offset, page.Limit = offset, limit
		entries, err := s.deps.Store.Audit.List(ctx, page)
		if err != nil {
			return nil, "", err
		}
		rows := make([]map[string]any, 0, len(entries))
		for _, e := range entries {
			rows = append(rows, auditExportRow(e, withErrors))
		}
		next := ""
		if len(entries) == limit {
			next = strconv.Itoa(offset + limit)
		}
		return rows, next, nil
	}
	result, err := export.Serve(ctx, w, spec, pager)
	msg := ""
	if err != nil {
		msg, _ = clientError(err)
	}
	s.exports.finish(id, result.Rows, result.Outcome(err), msg, time.Now())
	s.auditAuditExport(context.WithoutCancel(ctx), actor, subject, spec, result, err)
	switch {
	case err == nil:
	case !result.Started:
		writeError(w, s.deps.Logger, err)
	default:
		// The status line is out: only a broken response tells the browser
		// the file is incomplete.
		panic(http.ErrAbortHandler)
	}
}

func auditExportRow(e models.AuditEntry, withErrors bool) map[string]any {
	row := map[string]any{
		"time": e.Time, "event": e.Event, "risk": e.Risk, "result": string(e.Result),
		"connectionId": e.ConnectionID, "remoteAddr": e.RemoteAddr,
	}
	if len(e.Params) > 0 {
		row["params"] = e.Params
	}
	if withErrors {
		row["error"] = e.Error
	}
	return row
}

func (s *Server) auditAuditExport(ctx context.Context, actor, subject models.User, spec export.Spec, result export.Result, err error) {
	outcome := result.Outcome(err)
	auditResult := models.AuditAllowed
	if err != nil {
		auditResult = models.AuditError
	}
	risk := plugin.RiskSafe
	if actor.ID != subject.ID {
		risk = plugin.RiskPrivileged
	}
	s.deps.Audit.Record(ctx, audit.Event{
		User: actor, Event: auditExportEvent, RouteID: auditExportEvent, Risk: string(risk), Result: auditResult,
		Params: map[string]string{
			"subject": subject.ID, "format": string(spec.Format),
			"rows": strconv.Itoa(result.Rows), "outcome": string(outcome),
		},
		Err: err,
	})
}
