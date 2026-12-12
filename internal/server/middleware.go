package server

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type ctxKey int

const (
	ctxUser ctxKey = iota
	ctxSession
)

func userFrom(ctx context.Context) (models.User, bool) {
	u, ok := ctx.Value(ctxUser).(models.User)
	return u, ok
}

func sessionFrom(ctx context.Context) (auth.Session, bool) {
	s, ok := ctx.Value(ctxSession).(auth.Session)
	return s, ok
}

// authenticate resolves the session cookie to a live user and returns a context
// carrying the user + session. It writes the error response and reports false on
// any failure. It does not enforce CSRF — that is the caller's choice.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (context.Context, bool) {
	sess, ok := s.sessionFromCookies(r)
	if !ok {
		writeAuthRequired(w, s.deps.Logger, plugin.ErrUnauthorized)
		return nil, false
	}
	user, err := s.deps.Store.Users.GetByID(r.Context(), sess.UserID)
	if err != nil {
		writeAuthRequired(w, s.deps.Logger, plugin.ErrUnauthorized)
		return nil, false
	}
	if user.Disabled || sess.SessionVersion != user.SessionVersion {
		s.deps.SessionMgr.Destroy(sess.ID)
		auth.ClearSessionCookie(w, isTLS(r))
		writeAuthRequired(w, s.deps.Logger, plugin.ErrUnauthorized)
		return nil, false
	}
	ctx := context.WithValue(r.Context(), ctxUser, user)
	ctx = context.WithValue(ctx, ctxSession, sess)
	return ctx, true
}

// sessionFromCookies picks the session among every cookie carrying the session
// name. A sibling origin on the same host (the proxy origin shares cookies
// across ports) can toss extra copies with narrower paths; junk copies are
// skipped, and two valid sessions for different users are refused rather than
// guessed between, so a tossed cookie can neither log the user out nor swap
// their identity.
func (s *Server) sessionFromCookies(r *http.Request) (auth.Session, bool) {
	name := auth.SessionCookieNameFor(isTLS(r))
	var found auth.Session
	ok := false
	for _, c := range r.Cookies() {
		if c.Name != name {
			continue
		}
		sess, valid := s.deps.SessionMgr.Get(c.Value)
		if !valid {
			continue
		}
		if ok && sess.UserID != found.UserID {
			return auth.Session{}, false
		}
		if !ok {
			found, ok = sess, true
		}
	}
	return found, ok
}

// requireAuth authenticates the session and enforces CSRF on state-changing
// methods. It guards every browser API route that carries our CSRF token.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := s.authenticate(w, r)
		if !ok {
			return
		}
		if isStateChanging(r.Method) {
			if sess, _ := sessionFrom(ctx); !sess.ValidateCSRF(r) {
				writeError(w, s.deps.Logger, plugin.ErrForbidden)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// requireAdmin gates a route group to platform admins (used for user/role and
// invitation management). It runs inside the authenticated group.
func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _ := userFrom(r.Context())
		if !user.HasRole(models.RoleAdmin) {
			writeError(w, s.deps.Logger, plugin.ErrForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isStateChanging(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isTLS(r *http.Request) bool {
	return r.TLS != nil || forwardedProto(r) == "https"
}

func requestHost(r *http.Request) string {
	if host := forwardedValue(r.Header.Get("Forwarded"), "host"); host != "" {
		return host
	}
	if host := firstHeaderValue(r.Header.Get("X-Forwarded-Host")); host != "" {
		return host
	}
	return r.Host
}

func forwardedProto(r *http.Request) string {
	if proto := forwardedValue(r.Header.Get("Forwarded"), "proto"); proto != "" {
		return strings.ToLower(proto)
	}
	return strings.ToLower(firstHeaderValue(r.Header.Get("X-Forwarded-Proto")))
}

func firstHeaderValue(value string) string {
	if value == "" {
		return ""
	}
	value = strings.Split(value, ",")[0]
	return strings.Trim(strings.TrimSpace(value), `"`)
}

func forwardedValue(header, key string) string {
	if header == "" {
		return ""
	}
	part := strings.Split(header, ",")[0]
	for _, pair := range strings.Split(part, ";") {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || strings.ToLower(strings.TrimSpace(name)) != key {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), `"`)
	}
	return ""
}

// withRemoteAddr stashes the request source on the context so every audit event
// recorded during the request carries the caller's source IP.
func (s *Server) withRemoteAddr(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := audit.WithRemoteAddr(r.Context(), clientIP(r))
		ctx = audit.WithSource(ctx, audit.SourceHTTP, "")
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func clientIP(r *http.Request) string {
	peer := remoteHost(r.RemoteAddr)
	if !trustedProxyPeer(peer) {
		return peer
	}
	for _, value := range []string{
		forwardedValue(r.Header.Get("Forwarded"), "for"),
		firstHeaderValue(r.Header.Get("X-Forwarded-For")),
		firstHeaderValue(r.Header.Get("X-Real-IP")),
	} {
		if ip := forwardedIP(value); ip != "" {
			return ip
		}
	}
	return peer
}

func remoteHost(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}

func trustedProxyPeer(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast()
}

func forwardedIP(value string) string {
	value = strings.Trim(strings.TrimSpace(value), `"`)
	if value == "" || strings.EqualFold(value, "unknown") {
		return ""
	}
	if strings.HasPrefix(value, "[") {
		if end := strings.IndexByte(value, ']'); end > 0 {
			value = value[1:end]
		}
	} else if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	value = strings.Trim(value, "[]")
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return ""
	}
	return addr.String()
}
