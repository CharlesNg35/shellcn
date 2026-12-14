package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/export"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	auditExportEvent = "audit.export"
	// auditExportTruncatedHeader carries the row cap when the export is known
	// to hold more rows than it, so the page can say the file stops there.
	auditExportTruncatedHeader = "X-Export-Truncated"
)

// auditExportMaxRows is a variable so tests can reach the cap quickly.
var auditExportMaxRows = export.DefaultMaxRows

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
// through the one streamed exporter. The window ends when the export starts
// and pages follow the last row read, so rows written meanwhile can neither
// appear nor repeat a row.
func (s *Server) serveAuditExport(w http.ResponseWriter, r *http.Request, actor, subject models.User, withErrors bool) {
	ctx := r.Context()
	spec := export.Spec{Format: export.Format(r.URL.Query().Get("format")), Name: "audit-" + subject.Username, MaxRows: auditExportMaxRows}
	if spec.Format == "" {
		spec.Format = export.CSV
	}
	refuse := func(status int, err error) {
		s.auditAuditExport(context.WithoutCancel(ctx), actor, subject, spec, export.Result{}, err)
		if status != 0 {
			writeJSON(w, status, errorEnvelope{Error: err.Error()})
			return
		}
		writeError(w, s.deps.Logger, err)
	}
	filter, err := auditFilterFromRequest(r, subject.ID, 0, 0)
	if err != nil {
		refuse(0, err)
		return
	}
	if now := time.Now(); filter.Until.IsZero() || filter.Until.After(now) {
		filter.Until = now
	}
	spec.Columns = auditExportColumns
	if withErrors {
		spec.Columns = adminAuditExportColumns
	}
	if spec, err = spec.Normalize(); err != nil {
		refuse(0, fmt.Errorf("%w: %w", plugin.ErrInvalidInput, err))
		return
	}
	// An audit export takes one of the actor's export slots, shared with
	// connection exports.
	id, ok := s.exports.reserve(actor.ID, "", auditExportEvent, "", spec, time.Now())
	if !ok {
		refuse(http.StatusTooManyRequests, fmt.Errorf("you already have %d exports running; wait for one to finish or cancel it", maxExportsPerUser))
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if _, err := s.exports.start(id, actor.ID, "", cancel); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}

	// The window is pinned, so a count over the cap means the file will stop
	// at it; rows committed late can only add to that.
	if total, err := s.deps.Store.Audit.Count(ctx, filter); err == nil && total > int64(spec.MaxRows) {
		spec.Name += "-truncated"
		w.Header().Set(auditExportTruncatedHeader, strconv.Itoa(spec.MaxRows))
	}
	result, err := export.Serve(ctx, w, spec, auditExportPager(s.deps.Store.Audit, filter, withErrors))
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

// auditExportPager pages newest first by (time, id), the cursor naming the
// last row read.
func auditExportPager(audit store.AuditStore, filter store.AuditFilter, withErrors bool) export.Pager {
	return func(ctx context.Context, cursor string, limit int) ([]map[string]any, string, error) {
		page := filter
		page.Limit = limit
		if cursor != "" {
			at, id, ok := strings.Cut(cursor, "|")
			t, err := time.Parse(time.RFC3339Nano, at)
			if !ok || err != nil {
				return nil, "", fmt.Errorf("%w: bad cursor", plugin.ErrInvalidInput)
			}
			page.After = &store.AuditKey{Time: t, ID: id}
		}
		entries, err := audit.List(ctx, page)
		if err != nil {
			return nil, "", err
		}
		rows := make([]map[string]any, 0, len(entries))
		for _, e := range entries {
			rows = append(rows, auditExportRow(e, withErrors))
		}
		next := ""
		if len(entries) == limit {
			last := entries[len(entries)-1]
			next = last.Time.Format(time.RFC3339Nano) + "|" + last.ID
		}
		return rows, next, nil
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
