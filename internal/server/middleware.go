package server

import (
	"context"
	"net"
	"net/http"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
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
		if err := s.deps.SessionMgr.Destroy(sess.ID); err != nil {
			s.deps.Logger.Warn("revoke stale session", "err", err)
		}
		auth.ClearSessionCookie(w, s.secureRequest(r))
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
	name := auth.SessionCookieNameFor(s.secureRequest(r))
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

// isTLS, requestHost and clientIP believe Forwarded and X-Forwarded-* only
// from a trusted peer (a reverse proxy on a loopback or private address).
func isTLS(r *http.Request) bool {
	return webproxy.ClientProto(r) == "https"
}

func requestHost(r *http.Request) string {
	return webproxy.ClientHost(r)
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
	if ip := webproxy.ClientIP(r); ip != "" {
		return ip
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}
