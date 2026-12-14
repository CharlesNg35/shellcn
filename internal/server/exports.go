package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/export"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/secrets"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const exportAuditEvent = "data.export"

// A long export re-checks that its user may still read the connection every
// exportRecheckPages pages or exportRecheckEvery, whichever comes first.
var exportRecheckPages = 50

const exportRecheckEvery = 60 * time.Second

type exportRequest struct {
	RouteID string `json:"routeId"`
	// Query is the list request's query string as the grid sends it (p.*
	// params, filter, sort, where); cursor and limit are the export's own.
	Query string `json:"query"`
	export.Spec
}

type exportTicketBody struct {
	ID string `json:"id"`
}

type exportTicketResponse struct {
	ID        string    `json:"id"`
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func sessionDigest(ctx context.Context) string {
	sess, ok := sessionFrom(ctx)
	if !ok {
		return ""
	}
	sum := sha256.Sum256([]byte(sess.ID))
	return hex.EncodeToString(sum[:16])
}

func exportParams(query url.Values) map[string]string {
	out := map[string]string{}
	for k, vs := range query {
		if name, ok := strings.CutPrefix(k, "p."); ok && name != "" && len(vs) > 0 {
			out[name] = vs[0]
		}
	}
	return out
}

// exportable reports why a route cannot be exported: only plain reads are.
func exportable(route plugin.Route) error {
	if route.IsStream() || route.Method != plugin.MethodGet || route.Risk != plugin.RiskSafe || route.RevealsSecret {
		return fmt.Errorf("%w: %s cannot be exported", plugin.ErrInvalidInput, route.ID)
	}
	return nil
}

// handleMintExport checks the export like the list request it repeats and
// issues the short-lived link the browser downloads it from.
func (s *Server) handleMintExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	connID := chi.URLParam(r, "id")
	conn, err := s.deps.Store.Connections.Get(ctx, connID)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	// The instance holding the connection's session runs the export, so the
	// mint, the download, its status and a cancel all meet the same job.
	if s.proxyIfRemoteLeaseHolder(w, r, conn, user.ID) {
		return
	}

	var req exportRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody)).Decode(&req); err != nil || req.RouteID == "" {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	query, err := url.ParseQuery(req.Query)
	if err != nil {
		writeError(w, s.deps.Logger, fmt.Errorf("%w: query", plugin.ErrInvalidInput))
		return
	}
	spec, err := req.Normalize()
	if err != nil {
		writeError(w, s.deps.Logger, fmt.Errorf("%w: %w", plugin.ErrInvalidInput, err))
		return
	}
	res, err := s.resolveRoute(ctx, user, connID, req.RouteID, exportParams(query))
	if err == nil {
		err = exportable(res.route)
	}
	if err != nil {
		if res.route.ID != "" {
			s.auditExport(ctx, res, spec, export.Result{}, export.Failed, err)
			s.incAuthzFailure(err)
		}
		writeError(w, s.deps.Logger, err)
		return
	}
	if _, err := s.acquireSession(ctx, res); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	id, ok := s.exports.reserve(user.ID, connID, req.RouteID, req.Query, spec, time.Now())
	if !ok {
		writeJSON(w, http.StatusTooManyRequests, errorEnvelope{Error: fmt.Sprintf("you already have %d exports running; wait for one to finish or cancel it", maxExportsPerUser)})
		return
	}
	body, _ := json.Marshal(exportTicketBody{ID: id})
	token, expires, err := s.deps.Tickets.MintExport(ctx, auth.DownloadTicket{
		ConnectionID: connID, RouteID: req.RouteID, UserID: user.ID, Session: sessionDigest(ctx), Body: body,
	})
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, exportTicketResponse{ID: id, Ticket: token, ExpiresAt: expires})
}

// handleExport redeems an export link and streams the rows. Authorization runs
// again here and then every few pages, so access lost meanwhile ends it.
func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	connID := chi.URLParam(r, "id")

	conn, err := s.deps.Store.Connections.Get(ctx, connID)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if s.proxyIfRemoteLeaseHolder(w, r, conn, user.ID) {
		return
	}
	ticket, err := s.deps.Tickets.RedeemExport(ctx, r.URL.Query().Get("ticket"), connID, user.ID, sessionDigest(ctx))
	if err != nil {
		writeError(w, s.deps.Logger, plugin.ErrUnauthorized)
		return
	}
	var body exportTicketBody
	if err := json.Unmarshal(ticket.Body, &body); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	job, err := s.exports.start(body.ID, user.ID, connID, cancel)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	query, _ := url.ParseQuery(job.query)
	res, err := s.resolveRoute(ctx, user, connID, job.routeID, exportParams(query))
	if err == nil {
		err = exportable(res.route)
	}
	if err != nil {
		s.exports.finish(body.ID, 0, export.Failed, "you can no longer read this connection", time.Now())
		if res.route.ID != "" {
			s.auditExport(ctx, res, job.spec, export.Result{}, export.Failed, err)
			s.incAuthzFailure(err)
		}
		writeError(w, s.deps.Logger, err)
		return
	}
	result, err := s.streamExport(ctx, w, res, query, job)
	outcome := result.Outcome(err)
	msg := ""
	if err != nil {
		msg, _ = clientError(err)
	}
	s.exports.finish(body.ID, result.Rows, outcome, msg, time.Now())
	s.auditExport(context.WithoutCancel(ctx), res, job.spec, result, outcome, err)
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

func (s *Server) streamExport(ctx context.Context, w http.ResponseWriter, res resolved, query url.Values, job exportStatus) (export.Result, error) {
	handle, err := s.acquireSession(ctx, res)
	if err != nil {
		return export.Result{}, err
	}
	pages, checked := 0, time.Now()
	fetch := func(ctx context.Context, cursor string, limit int) (export.ListPage, error) {
		if pages > 0 && (pages%exportRecheckPages == 0 || time.Since(checked) >= exportRecheckEvery) {
			if err := s.stillMayExport(ctx, res); err != nil {
				return export.ListPage{}, err
			}
			checked = time.Now()
		}
		q := url.Values{}
		for k, vs := range query {
			q[k] = vs
		}
		q.Del("cursor")
		q.Set("limit", strconv.Itoa(limit))
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		pctx, cancel := routeContext(ctx, res.route)
		defer cancel()
		rc := plugin.NewRequestContext(pctx, toPluginUser(res.user), handle, res.params, q, nil).
			WithStorage(s.pluginStorage(res)).
			WithProxyPrefix(connProxyPrefix(res.conn.ID))
		if pages == 0 {
			if err := rc.ValidateSchema(res.route.Input); err != nil {
				return export.ListPage{}, err
			}
		}
		pages++
		result, err := res.route.Handle(rc)
		if err != nil {
			return export.ListPage{}, err
		}
		masked, err := maskRouteResult(res.route, result)
		if err != nil {
			return export.ListPage{}, err
		}
		raw, err := json.Marshal(masked)
		if err != nil {
			return export.ListPage{}, err
		}
		return export.DecodePage(raw)
	}
	pager, state := export.ListPager(fetch)
	written := 0
	progress := func(ctx context.Context, cursor string, limit int) ([]map[string]any, string, error) {
		rows, next, err := pager(ctx, cursor, limit)
		written += len(rows)
		s.exports.progress(job.ID, min(written, job.spec.MaxRows))
		if state.TotalChanged {
			s.exports.changed(job.ID)
		}
		return rows, next, err
	}
	return export.Serve(ctx, w, job.spec, progress)
}

// stillMayExport repeats the authorization a long export started with,
// against the user, browser session, connection and grants as they are now.
func (s *Server) stillMayExport(ctx context.Context, res resolved) error {
	denied := fmt.Errorf("%w: access to this connection ended during the export", plugin.ErrForbidden)
	if sess, ok := sessionFrom(ctx); ok {
		if _, valid := s.deps.SessionMgr.Get(sess.ID); !valid {
			return denied
		}
	}
	user, err := s.deps.Store.Users.GetByID(ctx, res.user.ID)
	if err != nil {
		return denied
	}
	if sess, ok := sessionFrom(ctx); user.Disabled || (ok && sess.SessionVersion != user.SessionVersion) {
		return denied
	}
	conn, err := s.deps.Store.Connections.Get(ctx, res.conn.ID)
	if err != nil {
		return denied
	}
	if err := s.authorize(ctx, user, conn, res.route); err != nil {
		return denied
	}
	return nil
}

func (s *Server) auditExport(ctx context.Context, res resolved, spec export.Spec, result export.Result, outcome export.Outcome, err error) {
	params := map[string]string{}
	for k, v := range res.params {
		params[k] = v
	}
	params["route"] = res.route.ID
	params["format"] = string(spec.Format)
	params["rows"] = strconv.Itoa(result.Rows)
	params["outcome"] = string(outcome)
	auditResult := models.AuditAllowed
	if err != nil {
		auditResult = models.AuditError
		if _, status := clientError(err); status == http.StatusForbidden || status == http.StatusUnauthorized {
			auditResult = models.AuditDenied
		}
	}
	s.deps.Audit.Record(ctx, audit.Event{
		User: res.user, Event: exportAuditEvent, ConnectionID: res.conn.ID,
		RouteID: res.route.ID, Risk: string(res.route.Risk), Result: auditResult,
		Params: secrets.RedactParams(params, routeSecretKeys(res.route)), Err: err,
	})
}

func (s *Server) handleExportStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	connID := chi.URLParam(r, "id")
	if conn, err := s.deps.Store.Connections.Get(ctx, connID); err == nil && s.proxyIfRemoteLeaseHolder(w, r, conn, user.ID) {
		return
	}
	st, ok := s.exports.status(chi.URLParam(r, "exportID"), user.ID, connID, time.Now())
	if !ok {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleCancelExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	connID := chi.URLParam(r, "id")
	if conn, err := s.deps.Store.Connections.Get(ctx, connID); err == nil && s.proxyIfRemoteLeaseHolder(w, r, conn, user.ID) {
		return
	}
	job, withdrawn, ok := s.exports.cancel(chi.URLParam(r, "exportID"), user.ID, connID, time.Now())
	if !ok {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return
	}
	if withdrawn {
		res := resolved{user: user, conn: models.Connection{ID: connID}, route: plugin.Route{ID: job.routeID, Risk: plugin.RiskSafe}}
		s.auditExport(ctx, res, job.spec, export.Result{}, export.Aborted, context.Canceled)
	}
	w.WriteHeader(http.StatusNoContent)
}
