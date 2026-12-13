package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/telemetry"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// proxyAuthPath is where the proxy origin redeems a one-time code from the app.
const proxyAuthPath = "/__shellcn/proxy-auth"

var proxyRoute = plugin.Route{ID: "connection.proxy", Permission: "connection.proxy", Risk: plugin.RiskPrivileged, AuditEvent: "connection.proxy"}

// ProxyHandler serves proxied web apps on their own origin. The app session
// cookie is never accepted here, so a proxied page cannot act as the user on
// the app, and nothing it runs (scripts, service workers, storage) is
// same-origin with the app.
func (s *Server) ProxyHandler() http.Handler { return s.proxyRouter }

func (s *Server) proxyRoutes() chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(telemetry.RequestIDMiddleware)
	r.Use(s.withRemoteAddr)
	if s.deps.AccessLog {
		r.Use(s.accessLog)
	}
	r.Use(crossOriginGuard(nil))
	r.Get(proxyAuthPath, s.handleProxyAuth)
	r.With(s.requireProxySession).HandleFunc("/api/connections/{id}/proxy/*", s.handleConnectionProxy)
	r.NotFound(s.proxyFallback)
	return r
}

type proxySessionRequest struct {
	Path string `json:"path"`
}

type proxySessionResponse struct {
	URL string `json:"url"`
}

// handleProxySession mints the link that carries the signed-in user to one
// connection's proxy on the proxy origin.
func (s *Server) handleProxySession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	sess, _ := sessionFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if err := s.authorize(ctx, user, conn, proxyRoute); err != nil {
		s.auditEvent(ctx, resolved{user: user, conn: conn, route: proxyRoute}, models.AuditDenied, err)
		s.incAuthzFailure(err)
		writeError(w, s.deps.Logger, err)
		return
	}
	var req proxySessionRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	path, ok := cleanProxyPath(req.Path)
	if !ok {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}
	next := connProxyPrefix(conn.ID) + path
	q := url.Values{"code": {s.deps.ProxyAuth.MintCode(sess, conn.ID)}, "next": {next}}
	writeJSON(w, http.StatusOK, proxySessionResponse{URL: s.proxyBase(r, conn.ID) + proxyAuthPath + "?" + q.Encode()})
}

func (s *Server) handleProxyAuth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	next := r.URL.Query().Get("next")
	connID, ok := proxyTargetConnection(next)
	if !ok || !s.proxyHostAllowed(r, connID) {
		http.NotFound(w, r)
		return
	}
	grant, err := s.deps.ProxyAuth.RedeemCode(r.Context(), r.URL.Query().Get("code"), connID)
	if err != nil {
		s.writeProxyAuthRequired(w)
		return
	}
	if _, err := s.proxyGrantUser(r.Context(), grant); err != nil {
		s.writeProxyAuthRequired(w)
		return
	}
	auth.SetProxyCookie(w, s.deps.ProxyAuth.IssueSession(grant), connProxyPrefix(connID)+"/", grant.ExpiresAt, strings.HasPrefix(s.proxyBase(r, connID), "https:"))
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// requireProxySession authenticates a proxy-origin request with the proxy
// cookie of the connection in the path.
func (s *Server) requireProxySession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connID := chi.URLParam(r, "id")
		if !s.proxyHostAllowed(r, connID) {
			http.NotFound(w, r)
			return
		}
		grant, ok := s.proxyGrantFromCookies(r, connID)
		if !ok {
			s.writeProxyAuthRequired(w)
			return
		}
		user, err := s.proxyGrantUser(r.Context(), grant)
		if err != nil {
			s.writeProxyAuthRequired(w)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxUser, user)))
	})
}

// proxyGrantFromCookies picks connID's proxy grant among every proxy cookie.
// A proxied app on a shared proxy origin can plant its own user's cookie with
// a narrower path, so grants for different users are refused rather than
// guessed between. When the browser also sends app session cookies (port mode
// shares cookies across ports) the grant must come from one of them, and
// cookies that disagree on the user refuse the request: a page can plant a
// second app session next to the victim's to make the binding ambiguous.
func (s *Server) proxyGrantFromCookies(r *http.Request, connID string) (auth.ProxyGrant, bool) {
	var found auth.ProxyGrant
	ok := false
	for _, c := range r.Cookies() {
		if c.Name != auth.ProxyCookieName {
			continue
		}
		grant, err := s.deps.ProxyAuth.ParseSession(c.Value, connID)
		if err != nil {
			continue
		}
		if ok && grant.UserID != found.UserID {
			return auth.ProxyGrant{}, false
		}
		if !ok {
			found, ok = grant, true
		}
	}
	if !ok {
		return auth.ProxyGrant{}, false
	}
	if !s.grantMatchesAppSessions(r, found) {
		return auth.ProxyGrant{}, false
	}
	return found, true
}

// grantMatchesAppSessions reports whether g may be used beside the app session
// cookies r carries: trivially when there are none (separate proxy origin),
// otherwise only when every valid one belongs to g's user and one of them is
// the session that minted g.
func (s *Server) grantMatchesAppSessions(r *http.Request, g auth.ProxyGrant) bool {
	present, minted := false, false
	for _, c := range r.Cookies() {
		if c.Name != auth.SessionCookieNameFor(true) && c.Name != auth.SessionCookieNameFor(false) {
			continue
		}
		present = true
		sess, valid := s.deps.SessionMgr.Get(c.Value)
		if !valid {
			continue
		}
		if sess.UserID != g.UserID {
			return false
		}
		if auth.SessionDigest(sess.ID) == g.SessionDigest {
			minted = true
		}
	}
	return !present || minted
}

// proxyGrantUser re-checks the app session behind a proxy credential, so a
// logout, a disabled account or a revoked session ends proxy access too.
func (s *Server) proxyGrantUser(ctx context.Context, g auth.ProxyGrant) (models.User, error) {
	if s.deps.SessionMgr.RevokedDigest(g.SessionDigest) {
		return models.User{}, plugin.ErrUnauthorized
	}
	user, err := s.deps.Store.Users.GetByID(ctx, g.UserID)
	if err != nil || user.Disabled || user.SessionVersion != g.SessionVersion {
		return models.User{}, plugin.ErrUnauthorized
	}
	return user, nil
}

func (s *Server) writeProxyAuthRequired(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, "This proxied app needs to be opened again from ShellCN.\n")
}

// proxyFallback recovers root-absolute navigations a proxied app makes outside
// its prefix, using the prefix marker and the Referer.
func (s *Server) proxyFallback(w http.ResponseWriter, r *http.Request) {
	if target := webProxyEscapeRedirectTarget(r); target != "" {
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
		return
	}
	http.NotFound(w, r)
}

// proxyBase is the proxy origin the browser uses for connID, without a
// trailing slash.
func (s *Server) proxyBase(r *http.Request, connID string) string {
	if o := s.deps.ProxyOrigin; o != nil {
		host := o.Host
		if o.Wildcard {
			host = proxyHostLabel(connID) + "." + host
		}
		return o.Scheme + "://" + host
	}
	scheme := s.publicScheme(r, "https", "http")
	host := s.publicHost(r)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return scheme + "://" + net.JoinHostPort(strings.Trim(host, "[]"), s.deps.ProxyPort)
}

// proxyHostAllowed pins a per-connection subdomain to its own connection.
func (s *Server) proxyHostAllowed(r *http.Request, connID string) bool {
	o := s.deps.ProxyOrigin
	if o == nil || !o.Wildcard {
		return true
	}
	return strings.EqualFold(requestHost(r), proxyHostLabel(connID)+"."+o.Host)
}

// isProxyOriginHost reports whether a request reached the app listener under
// the configured proxy origin (a single-port deployment routing both hosts).
func (s *Server) isProxyOriginHost(r *http.Request) bool {
	o := s.deps.ProxyOrigin
	if o == nil {
		return false
	}
	host := strings.ToLower(requestHost(r))
	if o.Wildcard {
		return strings.HasSuffix(host, "."+o.Host)
	}
	return host == o.Host
}

// proxyHostLabel derives a DNS label for a connection that does not depend on
// the shape of its id.
func proxyHostLabel(connID string) string {
	sum := sha256.Sum256([]byte(connID))
	return "c" + hex.EncodeToString(sum[:16])
}

// proxyTargetConnection reads the connection from a proxy path and rejects
// anything that is not a plain path under a connection's proxy prefix.
func proxyTargetConnection(next string) (string, bool) {
	if next == "" || strings.ContainsAny(next, "\\\t\r\n") || strings.HasPrefix(next, "//") {
		return "", false
	}
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" || u.Opaque != "" || hasDotSegment(u.Path) {
		return "", false
	}
	rest, ok := strings.CutPrefix(u.EscapedPath(), "/api/connections/")
	if !ok {
		return "", false
	}
	escapedID, tail, ok := strings.Cut(rest, "/")
	if !ok || !strings.HasPrefix(tail, "proxy/") {
		return "", false
	}
	id, err := url.PathUnescape(escapedID)
	if err != nil || id == "" || connProxyPrefix(id)+"/" != "/api/connections/"+escapedID+"/proxy/" {
		return "", false
	}
	return id, true
}

// cleanProxyPath normalizes the app-requested path inside a connection proxy.
func cleanProxyPath(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/", true
	}
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\t\r\n") {
		return "", false
	}
	u, err := url.Parse(p)
	if err != nil || u.IsAbs() || u.Host != "" || u.Opaque != "" || hasDotSegment(u.Path) {
		return "", false
	}
	out := u.EscapedPath()
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out, true
}

// requireLeaseForward admits only requests relayed by a peer instance. The app
// origin never serves proxied pages to a browser; a peer that does not hold a
// connection's live session relays the proxy-origin request here.
func requireLeaseForward(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(leaseProxyHeader) == "" {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hasDotSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}
