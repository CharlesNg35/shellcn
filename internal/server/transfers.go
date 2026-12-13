package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const transferAuditEvent = "files.transfer"

// Conflict policies, sent to the target's upload route the way the browser's
// own uploads send them.
const (
	conflictFail      = "fail"
	conflictOverwrite = "overwrite"
	conflictKeepBoth  = "keep_both"
)

type fileBrowserEnd struct {
	ConnectionID string `json:"connectionId"`
	// Listing is the file browser's listing route; it names the browser, whose
	// manifest config gives the other operations.
	Listing string `json:"listing"`
	// Params are the params every operation of that browser shares (its
	// controls and source params), without the path.
	Params map[string]string `json:"params"`
}

type transferItem struct {
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
}

type transferRequest struct {
	Mode     string         `json:"mode"`
	Source   fileBrowserEnd `json:"source"`
	Items    []transferItem `json:"items"`
	Target   fileBrowserEnd `json:"target"`
	Folder   string         `json:"folder"`
	Conflict string         `json:"conflict"`
}

// browserEnd is one side of a transfer, resolved against its manifest.
type browserEnd struct {
	conn    models.Connection
	browser plugin.FileBrowser
	params  map[string]string
}

func (e browserEnd) pathParam() string {
	if e.browser.Config.PathParam != "" {
		return e.browser.Config.PathParam
	}
	return "path"
}

// with returns the end's shared params plus the given ones.
func (e browserEnd) with(kv ...string) map[string]string {
	out := make(map[string]string, len(e.params)+len(kv)/2)
	for k, v := range e.browser.Source.Params {
		out[k] = v
	}
	for k, v := range e.params {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

func (s *Server) browserEnd(ctx context.Context, end fileBrowserEnd) (browserEnd, error) {
	conn, err := s.deps.Store.Connections.Get(ctx, end.ConnectionID)
	if err != nil {
		return browserEnd{}, err
	}
	m, ok := s.deps.Plugins.Manifest(conn.Protocol)
	if !ok {
		return browserEnd{}, plugin.ErrNotFound
	}
	fb, ok := m.FileBrowserListing(end.Listing)
	if !ok {
		return browserEnd{}, fmt.Errorf("%w: %s has no file browser listed by %q", plugin.ErrInvalidInput, conn.Name, end.Listing)
	}
	return browserEnd{conn: conn, browser: fb, params: end.Params}, nil
}

func (r transferRequest) validate() error {
	switch {
	case r.Mode != "copy" && r.Mode != "move":
		return fmt.Errorf("%w: mode must be copy or move", plugin.ErrInvalidInput)
	case r.Conflict != conflictFail && r.Conflict != conflictOverwrite && r.Conflict != conflictKeepBoth:
		return fmt.Errorf("%w: conflict must be fail, overwrite or keep_both", plugin.ErrInvalidInput)
	case len(r.Items) == 0 || r.Folder == "":
		return fmt.Errorf("%w: nothing to transfer", plugin.ErrInvalidInput)
	}
	for _, it := range r.Items {
		if it.Path == "" || path.Base(it.Path) == "/" || path.Base(it.Path) == "." {
			return fmt.Errorf("%w: %q cannot be transferred", plugin.ErrInvalidInput, it.Path)
		}
	}
	return nil
}

// routesFor lists the routes a transfer will call, so every one is authorized
// before the first byte moves.
func (r transferRequest) routesFor(src, dst browserEnd) (srcRoutes, dstRoutes []string, err error) {
	dirs := false
	for _, it := range r.Items {
		dirs = dirs || it.IsDir
	}
	srcCfg, dstCfg := src.browser.Config, dst.browser.Config
	srcRoutes = []string{srcCfg.Routes.Download}
	dstRoutes = []string{dstCfg.Upload.RouteID, dst.browser.Source.RouteID}
	if dirs {
		srcRoutes = append(srcRoutes, src.browser.Source.RouteID)
		dstRoutes = append(dstRoutes, dstCfg.Routes.Mkdir)
	}
	if r.Mode == "move" {
		srcRoutes = append(srcRoutes, srcCfg.Routes.Delete)
	}
	for _, id := range append(append([]string{}, srcRoutes...), dstRoutes...) {
		if id == "" {
			return nil, nil, fmt.Errorf("%w: one of these file browsers cannot do this transfer", plugin.ErrNotSupported)
		}
	}
	if !dst.browser.Config.Writable || dstCfg.Upload.FieldName == "" {
		return nil, nil, fmt.Errorf("%w: %s is read-only here", plugin.ErrForbidden, dst.conn.Name)
	}
	return srcRoutes, dstRoutes, nil
}

// handleStartTransfer copies or moves files from one connection's file
// browser to another's, streaming each file through the gateway. Every step
// runs as the route it is (download, list, upload, mkdir, delete) on its own
// connection, so each is authorized and audited on its side.
func (s *Server) handleStartTransfer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	var req transferRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody)).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	src, err := s.browserEnd(ctx, req.Source)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	dst, err := s.browserEnd(ctx, req.Target)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	srcRoutes, dstRoutes, err := req.routesFor(src, dst)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	for _, check := range []struct {
		end    browserEnd
		routes []string
	}{{src, srcRoutes}, {dst, dstRoutes}} {
		for _, id := range check.routes {
			res, err := s.resolveRoute(ctx, user, check.end.conn.ID, id, check.end.with(check.end.pathParam(), "."))
			if err != nil {
				if res.route.ID != "" {
					s.auditEvent(ctx, res, models.AuditDenied, err)
					s.incAuthzFailure(err)
				}
				writeError(w, s.deps.Logger, err)
				return
			}
		}
	}
	run := &transferRun{s: s, user: user, src: src, dst: dst, req: req}
	if req.Conflict == conflictFail {
		taken, err := run.existingNames(ctx)
		if err != nil {
			writeError(w, s.deps.Logger, err)
			return
		}
		if len(taken) > 0 {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":     clashMessage(taken, req.Folder),
				"conflicts": taken,
			})
			return
		}
	}

	jobCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	id, ok := s.transfers.start(user.ID, cancel, time.Now())
	if !ok {
		cancel()
		writeJSON(w, http.StatusTooManyRequests, errorEnvelope{Error: fmt.Sprintf("you already have %d transfers running; wait for one to finish or cancel it", maxTransfersPerUser)})
		return
	}
	run.id = id
	go func() {
		defer cancel()
		err := run.run(jobCtx)
		outcome, msg := transferComplete, ""
		switch {
		case errors.Is(err, context.Canceled):
			outcome = transferCancelled
		case err != nil:
			outcome = transferFailed
			msg, _ = clientError(err)
		}
		s.transfers.finish(id, outcome, msg, time.Now())
		st, _ := s.transfers.status(id, user.ID)
		run.audit(context.WithoutCancel(jobCtx), st, err)
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"id": id})
}

func (s *Server) handleTransferStatus(w http.ResponseWriter, r *http.Request) {
	user, _ := userFrom(r.Context())
	st, ok := s.transfers.status(chi.URLParam(r, "transferID"), user.ID)
	if !ok {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleCancelTransfer(w http.ResponseWriter, r *http.Request) {
	user, _ := userFrom(r.Context())
	if !s.transfers.cancel(chi.URLParam(r, "transferID"), user.ID) {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// invokeOp runs one route on behalf of a transfer through the normal
// authorization, validation and audit path. The user is read again each time,
// so a user disabled meanwhile stops the transfer at its next step.
func (s *Server) invokeOp(ctx context.Context, userID, connID, routeID string, params map[string]string, query map[string][]string, body []byte, files map[string][]plugin.UploadedFile) (any, error) {
	user, err := s.deps.Store.Users.GetByID(ctx, userID)
	if err != nil || user.Disabled {
		return nil, fmt.Errorf("%w: your account can no longer run this transfer", plugin.ErrForbidden)
	}
	res, err := s.resolveRoute(ctx, user, connID, routeID, params)
	if err != nil {
		if res.route.ID != "" {
			s.auditEvent(ctx, res, models.AuditDenied, err)
			s.incAuthzFailure(err)
		}
		return nil, err
	}
	if res.route.IsStream() {
		return nil, plugin.ErrNotSupported
	}
	rctx, cancel := routeContext(ctx, res.route)
	defer cancel()
	handle, err := s.acquireSession(rctx, res)
	if err != nil {
		s.auditEvent(rctx, res, models.AuditError, err)
		return nil, err
	}
	var rc *plugin.RequestContext
	if files != nil {
		rc = plugin.NewMultipartRequestContext(rctx, toPluginUser(user), handle, res.params, query, nil, files)
	} else {
		rc = plugin.NewRequestContext(rctx, toPluginUser(user), handle, res.params, query, body)
	}
	rc = rc.WithStorage(s.pluginStorage(res)).WithProxyPrefix(connProxyPrefix(res.conn.ID))
	return s.invoke(rctx, res, rc)
}

func (t *transferRun) audit(ctx context.Context, st transferStatus, err error) {
	result := models.AuditAllowed
	if err != nil {
		result = models.AuditError
		if _, status := clientError(err); status == http.StatusForbidden || status == http.StatusUnauthorized {
			result = models.AuditDenied
		}
	}
	params := map[string]string{
		"mode": t.req.Mode, "from": t.src.conn.ID, "to": t.dst.conn.ID, "folder": t.req.Folder,
		"items": fmt.Sprint(len(t.req.Items)), "files": fmt.Sprint(st.Files), "folders": fmt.Sprint(st.Folders),
		"bytes": fmt.Sprint(st.Bytes), "outcome": string(st.Outcome),
	}
	for _, end := range []browserEnd{t.src, t.dst} {
		t.s.deps.Audit.Record(ctx, audit.Event{
			User: t.user, Event: transferAuditEvent, ConnectionID: end.conn.ID,
			RouteID: end.browser.Source.RouteID, Risk: string(plugin.RiskWrite), Result: result,
			Params: params, Err: err,
		})
	}
}

func clashMessage(taken []string, folder string) string {
	if len(taken) == 1 {
		return fmt.Sprintf("%s already exists in %s", taken[0], folder)
	}
	return fmt.Sprintf("%s and %d more already exist in %s", taken[0], len(taken)-1, folder)
}
