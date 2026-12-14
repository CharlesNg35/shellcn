package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
	Size  *int64 `json:"size"`
}

type transferRequest struct {
	Mode     string         `json:"mode"`
	Source   fileBrowserEnd `json:"source"`
	Items    []transferItem `json:"items"`
	Target   fileBrowserEnd `json:"target"`
	Folder   string         `json:"folder"`
	Conflict string         `json:"conflict"`
	// Resume retries a transfer into what its earlier attempt left: folders
	// it made are merged, and files already there at their size are skipped.
	Resume bool `json:"resume"`
}

// browserEnd is one side of a transfer, resolved against its manifest.
type browserEnd struct {
	conn    models.Connection
	browser plugin.FileBrowser
	params  map[string]string
	// target marks the end a transfer writes to.
	target bool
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
		if it.Path == "" {
			return fmt.Errorf("%w: an item has no path", plugin.ErrInvalidInput)
		}
		if err := validName(path.Base(it.Path)); err != nil {
			return err
		}
	}
	if r.Source.ConnectionID == r.Target.ConnectionID {
		folder := path.Clean("/" + r.Folder)
		for _, it := range r.Items {
			p := path.Clean("/" + it.Path)
			if folder == p || folder == path.Dir(p) || strings.HasPrefix(folder, p+"/") {
				return fmt.Errorf("%w: %s cannot go into its own folder or below itself", plugin.ErrInvalidInput, path.Base(p))
			}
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
		srcRoutes = append(srcRoutes, srcCfg.Routes.Delete, src.browser.Source.RouteID)
		if r.Conflict == conflictOverwrite {
			dstRoutes = append(dstRoutes, stagingRoutes(dst)...)
		}
	}
	for _, id := range append(append([]string{}, srcRoutes...), dstRoutes...) {
		if id == "" {
			return nil, nil, fmt.Errorf("%w: one of these file browsers cannot do this transfer; to replace files while moving, the target must be able to rename and delete", plugin.ErrNotSupported)
		}
	}
	if !dst.browser.Config.Writable || dstCfg.Upload.FieldName == "" {
		return nil, nil, fmt.Errorf("%w: %s is read-only here", plugin.ErrForbidden, dst.conn.Name)
	}
	return srcRoutes, dstRoutes, nil
}

// stagingRoutes are what replacing through a temporary copy needs on the
// target: delete to clear the way (and to remove the copy when it cannot be
// used) and rename to give the copy its name. A move that replaces always
// stages, so it never deletes an original before a whole copy exists.
func stagingRoutes(dst browserEnd) []string {
	return []string{dst.browser.Config.Routes.Rename, dst.browser.Config.Routes.Delete}
}

// mayCall reports whether the user may call every one of an end's routes.
func (s *Server) mayCall(ctx context.Context, user models.User, end browserEnd, routes ...string) bool {
	for _, id := range routes {
		if id == "" {
			return false
		}
		if _, err := s.resolveRoute(ctx, user, end.conn.ID, id, end.with(end.pathParam(), ".")); err != nil {
			return false
		}
	}
	return true
}

// replacePlan decides how a copy that replaces files writes them. With the
// target's rename and delete it stages them like a move. Without rename it
// overwrites in place, after a probe file shows the target is not the source
// folder itself; that probe needs delete. Without that, replacing is refused.
func (s *Server) replacePlan(ctx context.Context, user models.User, src, dst browserEnd) (staged bool, err error) {
	if !s.mayCall(ctx, user, src, src.browser.Source.RouteID) || !s.mayCall(ctx, user, dst, dst.browser.Config.Routes.Delete) {
		return false, fmt.Errorf("%w: replacing files on %s needs listing the source and deleting on the target, to make sure the target is not the source itself; skip the files that exist instead", plugin.ErrNotSupported, dst.conn.Name)
	}
	return s.mayCall(ctx, user, dst, dst.browser.Config.Routes.Rename), nil
}

// handleStartTransfer copies or moves files from one connection's file
// browser to another's, streaming each file through the gateway. Every step
// runs as the route it is (download, list, upload, mkdir, rename, delete) on
// its own connection, so each is authorized and audited on its side.
func (s *Server) handleStartTransfer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBody))
	var req transferRequest
	if err != nil || json.Unmarshal(raw, &req) != nil {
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
	// The job runs where both connections' sessions live.
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if s.proxyTransferToHolder(w, r, user.ID, src.conn, dst.conn) {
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
		var res resolved
		for _, id := range check.routes {
			res, err = s.resolveRoute(ctx, user, check.end.conn.ID, id, check.end.with(check.end.pathParam(), "."))
			if err != nil {
				if res.route.ID != "" {
					s.auditEvent(ctx, res, models.AuditDenied, err)
					s.incAuthzFailure(err)
				}
				writeError(w, s.deps.Logger, err)
				return
			}
		}
		// Opening both sessions here claims them for this instance.
		if _, err := s.acquireSession(ctx, res); err != nil {
			writeError(w, s.deps.Logger, err)
			return
		}
	}
	dst.target = true
	run := &transferRun{s: s, user: user, src: src, dst: dst, req: req}
	if req.Conflict == conflictOverwrite {
		run.staged = req.Mode == "move"
		if !run.staged {
			if run.staged, err = s.replacePlan(ctx, user, src, dst); err != nil {
				writeError(w, s.deps.Logger, err)
				return
			}
		}
	}
	if req.Conflict == conflictFail && !req.Resume {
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
	slot, err := s.claimTransferSlot(ctx, user.ID)
	if err != nil {
		cancel()
		s.writeTransferStartError(w, err)
		return
	}
	id, ok := s.transfers.start(user.ID, cancel, time.Now())
	if !ok {
		cancel()
		slot.release()
		s.writeTransferStartError(w, errTooManyTransfers)
		return
	}
	run.id = id
	slot.track(ctx, id)
	go func() {
		defer cancel()
		stop := slot.keep(jobCtx)
		err := run.run(jobCtx)
		stop()
		outcome, msg := transferComplete, ""
		switch {
		case errors.Is(err, context.Canceled):
			outcome = transferCancelled
		case err != nil:
			outcome = transferFailed
			msg = transferMessage(err, run.knownNames())
		}
		s.transfers.finish(id, outcome, msg, time.Now())
		if final(err) {
			s.transfers.update(id, func(st *transferStatus) { st.Final = true })
		}
		slot.release()
		st, _ := s.transfers.status(id, user.ID)
		run.audit(context.WithoutCancel(jobCtx), st, err)
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"id": id})
}

func (s *Server) writeTransferStartError(w http.ResponseWriter, err error) {
	if errors.Is(err, errTooManyTransfers) {
		writeJSON(w, http.StatusTooManyRequests, errorEnvelope{Error: err.Error()})
		return
	}
	writeError(w, s.deps.Logger, err)
}

func (s *Server) handleTransferStatus(w http.ResponseWriter, r *http.Request) {
	user, _ := userFrom(r.Context())
	id := chi.URLParam(r, "transferID")
	st, ok := s.transfers.status(id, user.ID)
	if !ok {
		if !s.proxyTransferToJob(w, r, id) {
			writeError(w, s.deps.Logger, plugin.ErrNotFound)
		}
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleCancelTransfer(w http.ResponseWriter, r *http.Request) {
	user, _ := userFrom(r.Context())
	id := chi.URLParam(r, "transferID")
	if !s.transfers.cancel(id, user.ID) {
		if !s.proxyTransferToJob(w, r, id) {
			writeError(w, s.deps.Logger, plugin.ErrNotFound)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

// final reports a failure that the same transfer, tried again, meets again.
func final(err error) bool {
	for _, sentinel := range []error{plugin.ErrTooLarge, plugin.ErrInvalidInput, plugin.ErrForbidden, plugin.ErrNotSupported} {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	return false
}

// plainMessage is the client's error text without the sentinel's
// "conflict: "-style prefix, for a status the user reads as a sentence. It
// starts with a capital only when it starts with prose: a file, folder or
// connection name keeps its case, since names are case-sensitive.
// transferMessage is the failure a person reads in the tray and the toast: it
// names the entry and the connection that failed, and says why in words, so
// they know what to fix before retrying.
func transferMessage(err error, names map[string]bool) string {
	var named *entryError
	if !errors.As(err, &named) {
		return plainMessage(err, names)
	}
	return named.path + " on " + named.conn + ": " + why(named.err, names)
}

// why gives the reason a call failed in words, by the kind of failure where
// the error carries one, then by a bare status, then the server's own text
// continuing the sentence.
func why(err error, names map[string]bool) string {
	switch {
	case errors.Is(err, plugin.ErrNotFound):
		return "it is not there any more; it may have been moved, renamed or deleted"
	case errors.Is(err, plugin.ErrForbidden):
		return "permission denied"
	case errors.Is(err, plugin.ErrUnauthorized):
		return "the server refused the connection's login"
	}
	msg := plainMessage(err, names)
	switch strings.ToLower(msg) {
	case "not found":
		return why(plugin.ErrNotFound, names)
	case "forbidden":
		return why(plugin.ErrForbidden, names)
	case "unauthorized":
		return why(plugin.ErrUnauthorized, names)
	case "internal server error", "bad gateway", "gateway timeout", "service unavailable", "unavailable":
		return "the server did not answer; check that it is reachable"
	}
	return continued(msg, names)
}

// continued lowers the first letter of a message that follows a colon,
// unless its first word is a name or an acronym.
func continued(msg string, names map[string]bool) string {
	msg = strings.TrimSuffix(msg, ".")
	first, _, _ := strings.Cut(msg, " ")
	first = strings.TrimRight(first, ":;,")
	if first == "" || names[first] {
		return msg
	}
	r, size := utf8.DecodeRuneInString(first)
	if strings.IndexFunc(first[size:], func(r rune) bool { return !unicode.IsLower(r) }) >= 0 {
		return msg
	}
	return string(unicode.ToLower(r)) + msg[size:]
}

func plainMessage(err error, names map[string]bool) string {
	msg, _ := clientError(err)
	for _, sentinel := range []error{
		plugin.ErrInvalidInput, plugin.ErrNotFound, plugin.ErrUnauthorized, plugin.ErrForbidden, plugin.ErrConflict,
		plugin.ErrUnavailable, plugin.ErrNotSupported, plugin.ErrAlreadyExists, plugin.ErrTooLarge,
	} {
		for strings.HasPrefix(msg, sentinel.Error()+": ") {
			msg = strings.TrimPrefix(msg, sentinel.Error()+": ")
		}
	}
	first, _, _ := strings.Cut(msg, " ")
	first = strings.TrimRight(first, ":;,")
	if first == "" || names[first] || strings.IndexFunc(first, func(r rune) bool { return r < 'a' || r > 'z' }) >= 0 {
		return msg
	}
	return strings.ToUpper(msg[:1]) + msg[1:]
}
