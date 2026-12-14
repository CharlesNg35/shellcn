package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/policy"
	"github.com/charlesng35/shellcn/internal/recording"
	"github.com/charlesng35/shellcn/internal/secrets"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/internal/telemetry"
	"github.com/charlesng35/shellcn/internal/transport"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

const (
	maxJSONBody        = 8 << 20
	maxMultipartMemory = 32 << 20
	// multipartOverhead leaves room for boundaries and part headers, so a batch
	// whose files add up to exactly the upload cap still fits.
	multipartOverhead = 1 << 20
)

func (s *Server) uploadLimit() int64 {
	if s.deps.MaxUploadBytes > 0 {
		return s.deps.MaxUploadBytes
	}
	return plugin.MaxUploadBytes
}

// pParams extracts renderer-supplied route params and scoped context values.
func pParams(r *http.Request) map[string]string {
	out := map[string]string{}
	for k, vs := range r.URL.Query() {
		if len(vs) > 0 && len(k) > 2 && k[:2] == "p." {
			out[k[2:]] = vs[0]
		}
	}
	return out
}

// resolved bundles route request state.
type resolved struct {
	user   models.User
	conn   models.Connection
	plg    plugin.Plugin
	route  plugin.Route
	params map[string]string
}

// resolve loads and authorizes a route request.
func (s *Server) resolve(r *http.Request) (resolved, error) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	connID := chi.URLParam(r, "id")
	routeID := chi.URLParam(r, "routeID")
	return s.resolveRoute(ctx, user, connID, routeID, pParams(r))
}

// resolveRoute is shared by HTTP dispatch and AI tool invocation.
func (s *Server) resolveRoute(ctx context.Context, user models.User, connID, routeID string, rawParams map[string]string) (resolved, error) {
	conn, err := s.deps.Store.Connections.Get(ctx, connID)
	if err != nil {
		return resolved{}, err // store.ErrNotFound → 404
	}
	plg, ok := s.deps.Plugins.Get(conn.Protocol)
	if !ok {
		return resolved{}, plugin.ErrNotFound
	}
	route, ok := s.deps.Plugins.Route(conn.Protocol, routeID)
	if !ok {
		return resolved{}, plugin.ErrNotFound
	}

	params, err := resolveRouteParams(route.Path, rawParams)
	if err != nil {
		return resolved{user: user, conn: conn, plg: plg, route: route, params: rawParams}, err
	}
	res := resolved{user: user, conn: conn, plg: plg, route: route, params: params}
	if err := s.authorize(ctx, user, conn, route); err != nil {
		return res, err
	}
	return res, nil
}

func resolveRouteParams(path string, got map[string]string) (map[string]string, error) {
	names := templateParamNames(path)
	if len(names) == 0 {
		return got, nil
	}
	out := make(map[string]string, len(got))
	for name, value := range got {
		out[name] = value
	}
	for name := range names {
		v := got[name]
		if v == "" {
			return nil, fmt.Errorf("%w: missing route param %q", plugin.ErrInvalidInput, name)
		}
		out[name] = v
	}
	return out, nil
}

func templateParamNames(path string) map[string]bool {
	out := map[string]bool{}
	for {
		start := strings.IndexByte(path, '{')
		if start < 0 {
			return out
		}
		path = path[start+1:]
		end := strings.IndexByte(path, '}')
		if end < 0 {
			return out
		}
		name := strings.TrimSpace(path[:end])
		if name != "" {
			out[name] = true
		}
		path = path[end+1:]
	}
}

// authorize resolves the user's grant on the connection and applies policy.
func (s *Server) authorize(ctx context.Context, user models.User, conn models.Connection, route plugin.Route) error {
	in := policy.AccessInput{
		User: user, Permission: route.Permission, Risk: route.Risk,
		ConnectionID: conn.ID, OwnerID: conn.OwnerID,
	}
	if conn.OwnerID != user.ID {
		if g, err := s.deps.Store.Grants.Get(ctx, conn.ID, user.ID); err == nil {
			in.HasGrant = true
			in.GrantAccess = g.Access
		}
	}
	return s.deps.Policy.Authorize(in)
}

// permissionCheck lets a handler check a further permission on the same
// connection, under the same policy as the route itself. The risk is never
// below the route's own, so a handler cannot weaken the check it escalates to.
func (s *Server) permissionCheck(res resolved) plugin.PermissionCheck {
	return func(ctx context.Context, permission string, risk plugin.RiskLevel) error {
		if risk.Rank() < res.route.Risk.Rank() {
			risk = res.route.Risk
		}
		return s.authorize(ctx, res.user, res.conn, plugin.Route{Permission: permission, Risk: risk})
	}
}

// handleConnectionProxy reverse-proxies a browser request through a connection.
func (s *Server) handleConnectionProxy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	// Proxying can reach internal services, so it is privileged. Each request
	// is audited with the path it asks for; the query is left out, since apps
	// carry tokens there.
	res := resolved{user: user, conn: conn, route: proxyRoute, params: map[string]string{
		"path": proxyAuditPath("/" + chi.URLParam(r, "*")),
	}}
	if err := s.authorize(ctx, user, conn, proxyRoute); err != nil {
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
		s.auditEvent(ctx, res, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	release := handle.TrackStream()
	defer release()
	proxier, ok := handle.Session().(plugin.HTTPProxy)
	if !ok {
		writeError(w, s.deps.Logger, plugin.ErrNotSupported)
		return
	}
	// The wildcard holds the plugin-defined target path; hand it over as the path,
	// preserving the original percent-encoding (chunk names carry %5B/%28 etc.).
	rp := r.Clone(ctx)
	rp.URL.Path = "/" + chi.URLParam(r, "*")
	rp.URL.RawPath = ""
	mark := "/" + conn.ID + "/proxy/"
	if i := strings.Index(r.URL.EscapedPath(), mark); i >= 0 {
		rp.URL.RawPath = "/" + r.URL.EscapedPath()[i+len(mark):]
	}
	rp.Header.Set(plugin.ProxyPrefixHeader, connProxyPrefix(conn.ID))
	if c, err := r.Cookie(webproxy.PrefixCookieName); err == nil {
		rp = rp.WithContext(webproxy.WithPrefixMarker(rp.Context(), c.Value))
	}
	webproxy.StripGatewayCookies(rp.Header)
	s.proxyAudit.request(ctx, res, rp)
	proxier.ServeHTTPProxy(w, rp)
}

const proxyAuditPathMax = 512

func proxyAuditPath(path string) string {
	path = strings.ToValidUTF8(path, "?")
	if r := []rune(path); len(r) > proxyAuditPathMax {
		return string(r[:proxyAuditPathMax]) + "…"
	}
	return path
}

// checkProtocolAvailable blocks opening a session for a protocol an admin has
// disabled, or restricted to admins, for this user.
func (s *Server) checkProtocolAvailable(ctx context.Context, user models.User, protocol string) error {
	if s.deps.Protocols == nil {
		return nil
	}
	ok, err := s.deps.Protocols.Allowed(ctx, protocol, user.HasRole(models.RoleAdmin))
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: this protocol is not available", plugin.ErrForbidden)
	}
	return nil
}

func (s *Server) acquireSession(ctx context.Context, res resolved) (*session.Handle, error) {
	if err := s.checkProtocolAvailable(ctx, res.user, res.conn.Protocol); err != nil {
		return nil, err
	}
	key := session.Key{ConnectionID: res.conn.ID, ActorScope: res.user.ID}
	handle, err := s.deps.Sessions.Acquire(ctx, key, res.user.ID, func(ctx context.Context) (plugin.Session, error) {
		cfg, plg, err := s.deps.Connector.Build(ctx, res.user, res.conn)
		if err != nil {
			return nil, err
		}
		cfg.ActorScope = key.ActorScope
		cfg.Storage = s.pluginStorage(res)
		return plg.Connect(ctx, cfg)
	})
	if err != nil {
		return nil, err
	}
	s.trackCredentialedSession(res)
	if gate, ok := handle.Session().(plugin.RouteGate); ok {
		if reason, blocked := gate.BlockedRoutes()[res.route.ID]; blocked {
			return nil, fmt.Errorf("%w: %s", plugin.ErrForbidden, reason)
		}
	}
	return handle, nil
}

func (s *Server) auditEvent(ctx context.Context, res resolved, result models.AuditResult, err error) {
	s.auditEventParams(ctx, res, result, res.params, err)
}

func (s *Server) auditEventParams(ctx context.Context, res resolved, result models.AuditResult, params map[string]string, err error) {
	s.deps.Audit.Record(ctx, audit.Event{
		User: res.user, Event: res.route.AuditEvent, ConnectionID: res.conn.ID,
		RouteID: res.route.ID, Risk: string(res.route.Risk), Result: result,
		Params: secrets.RedactParams(params, routeSecretKeys(res.route)), Err: err,
	})
}

// withConfirmation records the confirmation a critical request ran with.
func withConfirmation(params map[string]string, confirmed string) map[string]string {
	if confirmed == "" {
		return params
	}
	out := make(map[string]string, len(params)+1)
	for k, v := range params {
		out[k] = v
	}
	out[auditConfirmedKey] = confirmed
	return out
}

// withAuditDetails layers a handler's audit detail over the path parameters;
// a path parameter keeps its value when both name the same key, and a detail
// that names one of the core's own audit fields is dropped.
func withAuditDetails(params, details map[string]string) map[string]string {
	if len(details) == 0 {
		return params
	}
	out := make(map[string]string, len(params)+len(details))
	for k, v := range details {
		if !plugin.IsReservedAuditKey(k) {
			out[k] = v
		}
	}
	for k, v := range params {
		out[k] = v
	}
	return out
}

func routeSecretKeys(route plugin.Route) map[string]bool {
	if route.Input == nil {
		return nil
	}
	keys := map[string]bool{}
	for _, group := range route.Input.Groups {
		for _, field := range group.Fields {
			collectSecretKeys(keys, field)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	return keys
}

func collectSecretKeys(keys map[string]bool, field plugin.Field) {
	if field.Secret || field.Type == plugin.FieldPassword {
		keys[field.Key] = true
	}
	for _, child := range field.Fields {
		collectSecretKeys(keys, child)
	}
	if field.Item != nil {
		collectSecretKeys(keys, *field.Item)
	}
}

// handleRoute runs a plugin route through authz, session resolve, validation,
// audit, handler execution, and response normalization.
func (s *Server) handleRoute(w http.ResponseWriter, r *http.Request) {
	// Read before the connection loads, so a save landing anywhere between the
	// load and the dial is seen as a change.
	settings := s.settingsGeneration(chi.URLParam(r, "id"))
	res, err := s.resolve(r)
	if err != nil {
		// A matched-but-rejected route (bad param, authz) is audited and logged so
		// a 4xx isn't silent; a pure 404 (no route) stays quiet.
		if res.route.ID != "" {
			s.deps.Logger.Warn("route rejected", "route", res.route.ID, "connection", res.conn.ID, "err", err)
			s.auditEvent(r.Context(), res, models.AuditDenied, err)
			s.incAuthzFailure(err)
		}
		writeError(w, s.deps.Logger, err)
		return
	}

	if s.proxyIfRemoteLeaseHolder(w, r, res.conn, res.user.ID) {
		return
	}

	if res.route.IsStream() {
		s.serveStream(w, r, res, settings)
		return
	}
	// HEAD is allowed on GET routes so players/ServeContent can probe range support.
	methodOK := r.Method == string(res.route.Method) ||
		(r.Method == http.MethodHead && res.route.Method == plugin.MethodGet)
	if !methodOK {
		writeJSON(w, http.StatusMethodNotAllowed, errorEnvelope{Error: "method not allowed"})
		return
	}
	if !sameOriginNavigation(r) && (res.route.Risk == plugin.RiskPrivileged || res.route.Risk == plugin.RiskDestructive) {
		err := fmt.Errorf("%w: cross-origin request refused", plugin.ErrForbidden)
		s.auditEvent(r.Context(), res, models.AuditDenied, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	s.serveHTTP(w, r, res)
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request, res resolved) {
	ctx, cancel := routeContext(r.Context(), res.route)
	defer cancel()
	confirmation, err := requestConfirmation(r)
	if err != nil {
		s.auditEvent(ctx, res, models.AuditDenied, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	handle, err := s.acquireSession(ctx, res)
	if err != nil {
		s.auditEvent(ctx, res, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}

	rc, cleanup, err := s.bindRequest(w, r.WithContext(ctx), res, handle)
	if err != nil {
		s.auditEvent(ctx, res, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	defer cleanup()

	result, params, herr := s.execute(ctx, res, rc, confirmation)
	if herr != nil {
		writeError(w, s.deps.Logger, herr)
		return
	}
	if dl, ok := result.(*plugin.Download); ok {
		s.serveDownload(ctx, w, r, res, params, dl)
		return
	}
	if res.route.RevealsSecret || len(res.route.ShowOnce) > 0 || !res.route.Redaction().Empty() {
		w.Header().Set("Cache-Control", "no-store")
	}
	writeJSON(w, http.StatusOK, result)
}

// invoke is the shared validation, confirmation, handler, metrics, and audit
// core for a caller that consumes the result itself, so a download is audited
// as soon as its handler returns. confirmation is what the person typed to
// confirm a critical request.
func (s *Server) invoke(ctx context.Context, res resolved, rc *plugin.RequestContext, confirmation string) (any, error) {
	result, params, err := s.execute(ctx, res, rc, confirmation)
	if _, isDownload := result.(*plugin.Download); isDownload && err == nil {
		s.auditEventParams(ctx, res, models.AuditAllowed, params, nil)
	}
	return result, err
}

// execute validates, runs and audits a route, except that a download's audit
// waits for serveDownload, which knows whether the file reached the client;
// the params it returns are what that audit records.
func (s *Server) execute(ctx context.Context, res resolved, rc *plugin.RequestContext, confirmation string) (any, map[string]string, error) {
	if err := rc.ValidateSchema(res.route.Input); err != nil {
		s.auditEvent(ctx, res, models.AuditError, err)
		return nil, nil, err
	}
	need, err := res.route.RequestConfirmation(rc, res.conn.Name)
	if err != nil {
		s.auditEvent(ctx, res, models.AuditError, err)
		return nil, nil, err
	}
	confirmed, err := checkConfirmation(need, confirmation, actionLabel(res.plg, res.route.ID))
	if err != nil {
		s.auditEvent(ctx, res, models.AuditDenied, err)
		return nil, nil, err
	}
	if res.route.Method != plugin.MethodGet && plugin.EchoesRedactedValue(rc.Body(), plugin.RedactionOf(res.plg.Routes())) {
		err := fmt.Errorf("%w: a hidden value cannot be saved; enter the new value or leave the field unchanged", plugin.ErrInvalidInput)
		s.auditEvent(ctx, res, models.AuditError, err)
		return nil, nil, err
	}

	start := time.Now()
	result, herr := res.route.Handle(rc)
	if s.deps.Metrics != nil {
		label := "allowed"
		if herr != nil {
			label = "error"
		}
		s.deps.Metrics.ObserveAction(string(res.route.Risk), label, time.Since(start))
	}

	params := withConfirmation(withAuditDetails(res.params, rc.AuditDetails()), confirmed)
	if herr != nil {
		s.auditEventParams(ctx, res, auditResult(herr), params, herr)
		return nil, nil, herr
	}
	if _, isDownload := result.(*plugin.Download); isDownload {
		return result, params, nil
	}
	s.auditEventParams(ctx, res, models.AuditAllowed, params, nil)
	masked, err := maskRouteResult(res.route, result)
	return masked, params, err
}

// maskRouteResult applies a route's response masking. Every path that hands a
// route's result to a client goes through it, so an export masks exactly what
// the list response does.
func maskRouteResult(route plugin.Route, result any) (any, error) {
	return plugin.RedactResult(result, route.Redaction())
}

// InvokeRoute runs one non-streaming plugin route as the given user through the
// same authorization, validation, confirmation, and audit path as HTTP
// dispatch. confirmation is what the user typed to approve a critical call,
// never anything the request itself carries.
func (s *Server) InvokeRoute(ctx context.Context, user models.User, connID, routeID string, params map[string]string, body []byte, confirmation string) (any, error) {
	result, done, err := s.callRoute(ctx, user, connID, routeID, params, routeCall{body: body, confirmation: confirmation})
	done()
	return result, err
}

// routeCall is the request part of an in-process route call.
type routeCall struct {
	query        url.Values
	body         []byte
	files        map[string][]plugin.UploadedFile
	confirmation string
}

// callRoute is InvokeRoute with a query and uploaded files. The route's
// context lives until done is called, so a download's body can be read
// after the handler returned; done must always be called.
func (s *Server) callRoute(ctx context.Context, user models.User, connID, routeID string, params map[string]string, call routeCall) (any, func(), error) {
	noop := func() {}
	res, err := s.resolveRoute(ctx, user, connID, routeID, params)
	if err != nil {
		if res.route.ID != "" {
			s.auditEvent(ctx, res, models.AuditDenied, err)
			s.incAuthzFailure(err)
		}
		return nil, noop, err
	}
	if res.route.IsStream() {
		return nil, noop, plugin.ErrNotSupported
	}

	ctx, cancel := routeContext(ctx, res.route)
	handle, err := s.acquireSession(ctx, res)
	if err != nil {
		s.auditEvent(ctx, res, models.AuditError, err)
		cancel()
		return nil, noop, err
	}
	var rc *plugin.RequestContext
	if call.files != nil {
		rc = plugin.NewMultipartRequestContext(ctx, toPluginUser(user), handle, res.params, call.query, nil, call.files)
	} else {
		rc = plugin.NewRequestContext(ctx, toPluginUser(user), handle, res.params, call.query, call.body)
	}
	rc = rc.WithStorage(s.pluginStorage(res)).
		WithProxyPrefix(connProxyPrefix(res.conn.ID)).
		WithPermissionCheck(s.permissionCheck(res))
	result, err := s.invoke(ctx, res, rc, cleanConfirmation(call.confirmation))
	return result, cancel, err
}

// serveDownload writes dl and then audits what happened to it: a download that
// stops part way is recorded as an error with the bytes sent, not as allowed.
// A transfer that broke for a reason other than the client leaving then aborts
// the connection, so the browser does not keep a truncated file as complete.
func (s *Server) serveDownload(ctx context.Context, w http.ResponseWriter, r *http.Request, res resolved, params map[string]string, dl *plugin.Download) {
	sent, err := s.writeDownload(w, r, dl)
	// A client that leaves cancels ctx, and that is exactly the download whose
	// row must still be written.
	actx := context.WithoutCancel(ctx)
	if err == nil {
		s.auditEventParams(actx, res, models.AuditAllowed, params, nil)
		return
	}
	s.auditEventParams(actx, res, models.AuditError, params, fmt.Errorf("download stopped after %d bytes: %w", sent, err))
	var broken *streamBreak
	if errors.As(err, &broken) && !isBenignStreamError(broken.err) {
		if s.deps.Logger != nil {
			s.deps.Logger.Warn("download stream failed", "err", broken.err)
		}
		panic(http.ErrAbortHandler)
	}
}

// streamBreak is a failure after the response headers went out, when only
// aborting the connection can tell the client the file is incomplete.
type streamBreak struct{ err error }

func (e *streamBreak) Error() string { return e.err.Error() }
func (e *streamBreak) Unwrap() error { return e.err }

// countingWriter counts the body bytes written and keeps the first write error.
type countingWriter struct {
	http.ResponseWriter
	n   int64
	err error
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	c.n += int64(n)
	if err != nil && c.err == nil {
		c.err = err
	}
	return n, err
}

func (c *countingWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// writeDownload writes dl and reports the body bytes sent and why it stopped
// short, if it did. Failures before the headers are answered as errors here.
func (s *Server) writeDownload(rw http.ResponseWriter, r *http.Request, dl *plugin.Download) (int64, error) {
	w := &countingWriter{ResponseWriter: rw}
	if dl == nil || (dl.Body == nil && dl.Seeker == nil && dl.OpenRange == nil) {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return 0, plugin.ErrNotFound
	}
	name := path.Base(dl.Name)
	if name == "." || name == "/" || name == "" {
		name = "download"
	}
	mimeType := dl.MIME
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", mimeType)
	h.Set("X-Content-Type-Options", "nosniff")
	disposition := "attachment"
	if dl.Inline {
		disposition = "inline"
		h.Set("Content-Security-Policy", "sandbox")
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	if !dl.ModTime.IsZero() {
		h.Set("Last-Modified", dl.ModTime.UTC().Format(http.TimeFormat))
	}

	if dl.Seeker != nil {
		defer func() { _ = dl.Seeker.Close() }()
		http.ServeContent(w, r, name, dl.ModTime, dl.Seeker)
		if w.err != nil {
			return w.n, &streamBreak{w.err}
		}
		return w.n, nil
	}

	if dl.OpenRange != nil && dl.Size >= 0 {
		h.Set("Accept-Ranges", "bytes")
		start, length, status := resolveRange(r.Header.Get("Range"), dl.Size)
		if status == http.StatusRequestedRangeNotSatisfiable {
			h.Set("Content-Range", fmt.Sprintf("bytes */%d", dl.Size))
			writeJSON(w, status, errorEnvelope{Error: "range not satisfiable"})
			return 0, errors.New("range not satisfiable")
		}
		off, n := int64(0), dl.Size
		if status == http.StatusPartialContent {
			off, n = start, length
		}
		body, err := dl.OpenRange(off, n)
		if err != nil {
			for _, k := range []string{"Content-Disposition", "Content-Type", "Accept-Ranges", "Last-Modified", "Content-Security-Policy"} {
				h.Del(k)
			}
			writeError(w, s.deps.Logger, err)
			return 0, err
		}
		defer func() { _ = body.Close() }()
		if status == http.StatusPartialContent {
			h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, dl.Size))
		}
		h.Set("Content-Length", strconv.FormatInt(n, 10))
		w.WriteHeader(status)
		if r.Method == http.MethodHead {
			return 0, nil
		}
		return w.n, streamBody(io.LimitReader(body, n), w)
	}

	defer func() { _ = dl.Body.Close() }()
	if dl.Size >= 0 {
		h.Set("Content-Length", strconv.FormatInt(dl.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return 0, nil
	}
	return w.n, streamBody(dl.Body, w)
}

// resolveRange parses a single byte range.
func resolveRange(header string, size int64) (start, length int64, status int) {
	if !strings.HasPrefix(header, "bytes=") {
		return 0, 0, http.StatusOK
	}
	spec := strings.TrimPrefix(header, "bytes=")
	if spec == "" || strings.Contains(spec, ",") {
		return 0, 0, http.StatusOK
	}
	dash := strings.IndexByte(spec, '-')
	if dash < 0 {
		return 0, 0, http.StatusOK
	}
	startStr, endStr := spec[:dash], spec[dash+1:]
	if size == 0 {
		return 0, 0, http.StatusRequestedRangeNotSatisfiable
	}
	if startStr == "" {
		n, err := strconv.ParseInt(endStr, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, http.StatusRequestedRangeNotSatisfiable
		}
		if n > size {
			n = size
		}
		return size - n, n, http.StatusPartialContent
	}
	begin, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || begin < 0 || begin >= size {
		return 0, 0, http.StatusRequestedRangeNotSatisfiable
	}
	end := size - 1
	if endStr != "" {
		if end, err = strconv.ParseInt(endStr, 10, 64); err != nil || end < begin {
			return 0, 0, http.StatusRequestedRangeNotSatisfiable
		}
		if end > size-1 {
			end = size - 1
		}
	}
	return begin, end - begin + 1, http.StatusPartialContent
}

// streamBody copies a download after its headers are sent. A failure past that
// point can't become an error status, so the connection is aborted instead:
// ending the response normally would hand the browser a truncated file that
// looks complete.
func streamBody(src io.Reader, w *countingWriter) error {
	if _, err := io.Copy(w, src); err != nil {
		return &streamBreak{err}
	}
	return nil
}

func isBenignStreamError(err error) bool {
	return errors.Is(err, context.Canceled) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, net.ErrClosed)
}

func (s *Server) bindRequest(w http.ResponseWriter, r *http.Request, res resolved, sess plugin.Session) (*plugin.RequestContext, func(), error) {
	if isMultipart(r) {
		if res.route.Input == nil || !res.route.Input.HasFileField() {
			return nil, func() {}, plugin.ErrInvalidInput
		}
		limit := s.uploadLimit()
		r.Body = http.MaxBytesReader(w, r.Body, limit+multipartOverhead)
		if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, func() {}, fmt.Errorf("%w: the upload limit is %d MiB per request", plugin.ErrTooLarge, limit>>20)
			}
			return nil, func() {}, plugin.ErrInvalidInput
		}
		cleanup := func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}
		files := map[string][]plugin.UploadedFile{}
		for field, headers := range r.MultipartForm.File {
			for _, header := range headers {
				files[field] = append(files[field], plugin.NewUploadedFile(field, header))
			}
		}
		return plugin.NewMultipartRequestContext(r.Context(), toPluginUser(res.user), sess, res.params, r.URL.Query(), r.MultipartForm.Value, files).
			WithStorage(s.pluginStorage(res)).
			WithProxyPrefix(connProxyPrefix(res.conn.ID)).
			WithPermissionCheck(s.permissionCheck(res)), cleanup, nil
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBody))
	if err != nil {
		return nil, func() {}, plugin.ErrInvalidInput
	}
	return plugin.NewRequestContext(r.Context(), toPluginUser(res.user), sess, res.params, r.URL.Query(), body).
		WithStorage(s.pluginStorage(res)).
		WithProxyPrefix(connProxyPrefix(res.conn.ID)).
		WithPermissionCheck(s.permissionCheck(res)), func() {}, nil
}

// connProxyPrefix is the single source of truth for a connection's public
// proxy mount; plugins receive it via the request context and proxy header.
func connProxyPrefix(connID string) string {
	return "/api/connections/" + url.PathEscape(connID) + "/proxy"
}

func (s *Server) pluginStorage(res resolved) plugin.Storage {
	if s.deps.Store == nil || s.deps.Store.PluginStorage == nil {
		return nil
	}
	return storageBridge{
		inner:        s.deps.Store.PluginStorage,
		pluginID:     res.conn.Protocol,
		connectionID: res.conn.ID,
		ownerID:      res.user.ID,
	}
}

func isMultipart(r *http.Request) bool {
	return strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data")
}

// wsClientStream is the browser side of a WS pipe handed to a StreamHandler.
type wsClientStream struct {
	net.Conn
	ctx context.Context
}

func (s *wsClientStream) Context() context.Context { return s.ctx }

type activeConn struct {
	net.Conn
	lastActive atomic.Int64
	writes     atomic.Int64
}

func newActiveConn(conn net.Conn) *activeConn {
	c := &activeConn{Conn: conn}
	c.touch()
	return c
}

func (c *activeConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.touch()
	}
	return n, err
}

func (c *activeConn) Write(p []byte) (int, error) {
	c.writes.Add(1)
	c.touch()
	defer c.writes.Add(-1)
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.touch()
	}
	return n, err
}

func (c *activeConn) LastActive() time.Time {
	if c.writes.Load() > 0 {
		return time.Now()
	}
	n := c.lastActive.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

func (c *activeConn) touch() {
	c.lastActive.Store(time.Now().UnixNano())
}

func (s *Server) serveStream(w http.ResponseWriter, r *http.Request, res resolved, settings uint64) {
	ctx, cancel := routeContext(r.Context(), res.route)
	defer cancel()

	// Browsers can't set Authorization on a WS upgrade, so a param-scoped,
	// single-use ticket is mandatory; the origin is checked too.
	scope := auth.TicketScope{ConnectionID: res.conn.ID, RouteID: res.route.ID, Params: res.params, UserID: res.user.ID}
	if err := s.deps.Tickets.Redeem(r.URL.Query().Get("ticket"), scope); err != nil {
		s.rejectTicket(w, err, func(outcome models.AuditResult, err error) { s.auditEvent(ctx, res, outcome, err) })
		return
	}
	if !auth.CheckWSOrigin(r, s.publicOrigins()) {
		s.auditEvent(ctx, res, models.AuditDenied, plugin.ErrForbidden)
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}

	// Reject malformed WS params before any upstream session or recording opens.
	vc := plugin.NewRequestContext(ctx, toPluginUser(res.user), nil, res.params, r.URL.Query(), streamInput(res.route.Input, res.params))
	if err := vc.ValidateSchema(res.route.Input); err != nil {
		s.auditEvent(ctx, res, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}

	// Decide recording before opening the upstream session, so a forced policy
	// that cannot start denies the stream up front.
	pending, err := s.prepareRecording(ctx, r, res)
	if err != nil {
		s.auditEvent(ctx, res, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	defer pending.Finish()

	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
		Subprotocols:       []string{"binary"},
	})
	if err != nil {
		return // Accept already wrote the response
	}
	if s.deps.Metrics != nil {
		s.deps.Metrics.WSOpened()
		defer s.deps.Metrics.WSClosed()
	}

	// After accept, dial/auth failures can be sent as readable close reasons.
	handle, err := s.acquireSession(ctx, res)
	if err != nil {
		ref := telemetry.RequestID(ctx)
		code, reason, internal := streamEndStatus(err, false, ref)
		params := res.params
		if internal {
			params = withRef(params, ref)
			s.deps.Logger.Error("stream failed to open", "ref", ref, "route", res.route.ID, "err", err)
		}
		s.auditEventParams(ctx, res, models.AuditError, params, err)
		_ = c.Close(code, reason)
		return
	}
	if s.settingsGeneration(res.conn.ID) != settings {
		// The session may have dialed with the settings the save replaced.
		s.deps.Sessions.Close(session.Key{ConnectionID: res.conn.ID, ActorScope: res.user.ID})
		// The save's own access check ran before this stream registered, so a
		// user it took access from is told so here rather than told to retry.
		if denied := s.accessVerdictAtOpen(ctx, res); denied != nil {
			s.auditEvent(ctx, res, models.AuditDenied, denied)
			_ = c.Close(accessEndedStatus, accessEndedReason)
			return
		}
		_ = c.Close(websocket.StatusServiceRestart, settingsChangedReason)
		return
	}
	releaseStream := handle.TrackStream()
	defer releaseStream()
	s.auditEvent(ctx, res, models.AuditAllowed, nil)

	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var accessEnded atomic.Bool
	// The close frame goes out before the handler stops, or cancelling the
	// stream's context would drop the socket without it.
	closeWith := func(code websocket.StatusCode, reason string) func() {
		return func() {
			go func() {
				_ = c.Close(code, reason)
				cancel()
			}()
		}
	}
	endAccess := closeWith(accessEndedStatus, accessEndedReason)
	defer s.trackLiveStream(streamCtx, res, settings, func() {
		accessEnded.Store(true)
		endAccess()
	}, closeWith(websocket.StatusServiceRestart, settingsChangedReason))()
	terminal := s.streamKind(res) == plugin.StreamTerminal
	wire := streamWire(c.Subprotocol(), func(typ websocket.MessageType) net.Conn {
		nc := websocket.NetConn(streamCtx, c, typ)
		// NetConn lifts the read limit; without one a single frame can be as
		// large as the client likes and reach a plugin's recursive parser.
		c.SetReadLimit(s.streamMessageLimit())
		if terminal {
			return newCreditConn(streamCtx, nc, terminalCreditWindow)
		}
		return nc
	})
	conn := newActiveConn(wire)
	if keepAlive := s.streamKeepAlivePolicy(res); keepAlive.enabled {
		if keepAlive.controlReader {
			plugin.Go("stream control reader", func() { discardWebSocketReads(streamCtx, c, cancel) })
		}
		plugin.Go("stream keepalive", func() {
			if err := transport.KeepAliveWebSocketWhenIdle(streamCtx, c, conn.LastActive); err != nil {
				cancel()
				_ = c.CloseNow()
			}
		})
	}
	out, flushOut := s.streamOutput(res, conn)
	out = s.withMetricsHistory(res, handle, out)
	client := pending.Attach(&wsClientStream{Conn: out, ctx: streamCtx})
	if s.streamKind(res) == plugin.StreamLogs {
		client = plugin.GuardLogStream(client)
	}

	rc := plugin.NewRequestContext(streamCtx, toPluginUser(res.user), handle, res.params, r.URL.Query(), nil).
		WithAuditHook(func(ctx context.Context, result plugin.AuditResult, params map[string]string, err error) {
			s.auditEventParams(ctx, res, models.AuditResult(result), params, err)
		}).
		WithProxyPrefix(connProxyPrefix(res.conn.ID)).
		WithPermissionCheck(s.permissionCheck(res))
	err = plugin.Safely("stream "+res.route.ID, func() error { return res.route.Stream(rc, client) })
	// The line framer's partial line goes out through the UTF-8 wire before
	// the wire itself is flushed and the stream is closed.
	flushOut()
	flushStreamWire(wire)
	ref := telemetry.RequestID(ctx)
	code, reason, internal := streamEndStatus(err, s.shuttingDown.Load(), ref)
	code, reason, internal = overrideStreamEnd(code, reason, internal,
		s.settingsGeneration(res.conn.ID) != settings, accessEnded.Load())
	if internal {
		s.deps.Logger.Error("stream failed", "ref", ref, "route", res.route.ID, "err", err)
		s.auditEventParams(ctx, res, models.AuditError, withRef(res.params, ref), err)
	}
	_ = c.Close(code, reason)
}

// withRef adds the request reference an internal stream failure is reported
// under, so an operator can find the error behind a generic close reason.
func withRef(params map[string]string, ref string) map[string]string {
	out := make(map[string]string, len(params)+1)
	maps.Copy(out, params)
	if ref != "" {
		out["ref"] = ref
	}
	return out
}

// streamEndStatus picks the close frame for a finished stream handler. During
// shutdown upstream sessions are torn down under the handlers, so their errors
// are a side effect of the restart and the client is told the server is going
// away (a retryable close) instead. An internal failure is closed with the
// status text and ref, as HTTP answers it, and reported as internal so the
// caller logs and audits the real error.
func streamEndStatus(err error, shuttingDown bool, ref string) (websocket.StatusCode, string, bool) {
	switch {
	case shuttingDown:
		return websocket.StatusGoingAway, "The server is restarting.", false
	case err == nil:
		return websocket.StatusNormalClosure, "", false
	}
	err = cleanAgentError(err)
	status := statusFor(err)
	if plugin.ExposesStatus(status) {
		return streamFailureStatus(err), streamCloseReason(userMessage(err)), false
	}
	reason := http.StatusText(status)
	if ref != "" {
		reason += " (ref " + ref + ")"
	}
	return websocket.StatusInternalError, streamCloseReason(reason), true
}

// streamFailureStatus closes a stream that failed for a client-side reason
// with 4000 + its HTTP status (4400, 4403, 4404, ...), so viewers can tell a
// failure that will repeat from one worth retrying (1011).
func streamFailureStatus(err error) websocket.StatusCode {
	if status := statusFor(cleanAgentError(err)); status >= 400 && status < 500 {
		return websocket.StatusCode(4000 + status)
	}
	return websocket.StatusInternalError
}

// streamOutput frames log streams into whole lines; other kinds pass through.
func (s *Server) streamOutput(res resolved, conn net.Conn) (net.Conn, func()) {
	if s.streamKind(res) != plugin.StreamLogs {
		return conn, func() {}
	}
	lines := newLineFrameConn(conn)
	return lines, func() { _ = lines.Flush() }
}

type streamKeepAlivePolicy struct {
	enabled       bool
	controlReader bool
}

func (s *Server) streamKeepAlivePolicy(res resolved) streamKeepAlivePolicy {
	kind := s.streamKind(res)
	if kind == "" {
		return streamKeepAlivePolicy{}
	}
	return streamKindKeepAlivePolicy(kind)
}

func (s *Server) streamKind(res resolved) plugin.StreamKind {
	stream, _ := s.stream(res)
	return stream.Kind
}

func (s *Server) stream(res resolved) (plugin.Stream, bool) {
	m, ok := s.deps.Plugins.Manifest(res.conn.Protocol)
	if !ok {
		return plugin.Stream{}, false
	}
	return m.StreamByRoute(res.route.ID)
}

func streamKindHasContinuousClientReader(kind plugin.StreamKind) bool {
	return kind == plugin.StreamTerminal || kind == plugin.StreamDesktop || kind == plugin.StreamCanvas
}

func streamKindKeepAlivePolicy(kind plugin.StreamKind) streamKeepAlivePolicy {
	if streamKindHasContinuousClientReader(kind) {
		return streamKeepAlivePolicy{enabled: true}
	}
	switch kind {
	case plugin.StreamLogs, plugin.StreamResource, plugin.StreamMetrics, plugin.StreamTask:
		return streamKeepAlivePolicy{enabled: true, controlReader: true}
	}
	if kind == plugin.StreamQuery {
		return streamKeepAlivePolicy{enabled: true}
	}
	return streamKeepAlivePolicy{}
}

func discardWebSocketReads(ctx context.Context, c *websocket.Conn, cancel context.CancelFunc) {
	defer cancel()
	for {
		_, r, err := c.Reader(ctx)
		if err != nil {
			return
		}
		if _, err := io.Copy(io.Discard, r); err != nil {
			return
		}
	}
}

// streamCloseReason fits a message into a WebSocket close reason.
func streamCloseReason(msg string) string {
	const maxCloseReasonBytes = 120
	if len(msg) <= maxCloseReasonBytes {
		return msg
	}
	b := []byte(msg)[:maxCloseReasonBytes]
	for len(b) > 0 && !utf8.RuneStart(b[len(b)-1]) {
		b = b[:len(b)-1]
	}
	return string(b)
}

func routeContext(parent context.Context, route plugin.Route) (context.Context, context.CancelFunc) {
	if route.Timeout <= 0 {
		return parent, func() {}
	}
	return context.WithTimeout(parent, route.Timeout)
}

// prepareRecording resolves the stream recording decision.
func (s *Server) prepareRecording(ctx context.Context, r *http.Request, res resolved) (*recording.Pending, error) {
	manifest, ok := s.deps.Plugins.Manifest(res.conn.Protocol)
	if !ok {
		return s.deps.Recording.Prepare(ctx, recording.StreamInfo{})
	}
	stream, _ := manifest.StreamByRoute(res.route.ID)
	return s.deps.Recording.Prepare(ctx, recording.StreamInfo{
		User: res.user, Connection: res.conn, Manifest: manifest, Route: res.route,
		StreamID: stream.ID, Params: res.params, RemoteAddr: clientIP(r),
	})
}

func auditResult(err error) models.AuditResult {
	if err == nil {
		return models.AuditAllowed
	}
	return models.AuditError
}

// incAuthzFailure increments the authz-failure counter for a forbidden error.
func (s *Server) incAuthzFailure(err error) {
	if s.deps.Metrics != nil && statusFor(err) == http.StatusForbidden {
		s.deps.Metrics.IncAuthzFailure()
	}
}

type ticketRequest struct {
	RouteID string            `json:"routeId"`
	Params  map[string]string `json:"params"`
}

type ticketResponse struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (s *Server) handleMintTicket(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	connID := chi.URLParam(r, "id")

	var req ticketRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}

	conn, err := s.deps.Store.Connections.Get(ctx, connID)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	route, ok := s.deps.Plugins.Route(conn.Protocol, req.RouteID)
	if !ok {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return
	}
	// A ticket is only minted if the caller could perform the action over HTTP.
	if err := s.authorize(ctx, user, conn, route); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}

	token, expires := s.deps.Tickets.Mint(auth.TicketScope{
		ConnectionID: connID, RouteID: req.RouteID, Params: req.Params, UserID: user.ID,
	})
	writeJSON(w, http.StatusCreated, ticketResponse{Ticket: token, ExpiresAt: expires})
}

// DefaultStreamMessageLimit fits the largest query an editor accepts (256 KiB)
// and pasted terminal input with ample room.
const DefaultStreamMessageLimit int64 = 4 << 20

func (s *Server) streamMessageLimit() int64 {
	if s.deps.StreamMessageLimit > 0 {
		return s.deps.StreamMessageLimit
	}
	return DefaultStreamMessageLimit
}

// streamInput is a stream's input as a JSON body: a WS upgrade has none, so the
// route's input arrives as params. Params outside the schema (path and scope
// values) stay out; text fields stay text even when they look numeric.
func streamInput(schema *plugin.Schema, params map[string]string) []byte {
	if schema == nil {
		return nil
	}
	values := map[string]any{}
	for _, group := range schema.Groups {
		for _, field := range group.Fields {
			raw, ok := params[field.Key]
			if !ok {
				continue
			}
			var typed any
			if textField(field.Type) || json.Unmarshal([]byte(raw), &typed) != nil {
				typed = raw
			}
			values[field.Key] = typed
		}
	}
	body, _ := json.Marshal(values)
	return body
}

func textField(t plugin.FieldType) bool {
	switch t {
	case plugin.FieldText, plugin.FieldEmail, plugin.FieldURL, plugin.FieldTel, plugin.FieldPassword,
		plugin.FieldTextarea, plugin.FieldDuration, plugin.FieldCredentialRef, plugin.FieldAutocomplete:
		return true
	}
	return false
}
