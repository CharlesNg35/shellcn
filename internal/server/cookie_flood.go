package server

import (
	"net"
	"net/http"
	"strings"

	"github.com/charlesng35/shellcn/internal/auth"
)

// maxAuthCookies bounds the session and proxy cookies one request may carry.
// A browser sends at most one of each per path, so more means a page on the
// same site planted them (cookie tossing or bombing). Each candidate costs a
// session lookup or a MAC check, and while they stay the victim cannot use
// the site, so the request is refused. Only the names the request reads are
// counted: over HTTPS that is the __Host- session, which no sibling can
// plant, so a sibling cannot trigger the refusal there.
const maxAuthCookies = 16

const tooManyCookies = "too many ShellCN cookies for this site; clear this site's cookies in your browser, then sign in again"

func (s *Server) refuseCookieFlood(next http.Handler) http.Handler {
	return s.refuseFloodOf(next, func(r *http.Request) []string {
		return []string{auth.SessionCookieNameFor(s.secureRequest(r))}
	}, false)
}

// refuseProxyCookieFlood guards the proxy origin, whose grant check reads the
// proxy cookie and both session names.
func (s *Server) refuseProxyCookieFlood(next http.Handler) http.Handler {
	names := []string{auth.ProxyCookieName, auth.SessionCookieNameFor(true), auth.SessionCookieNameFor(false)}
	return s.refuseFloodOf(next, func(*http.Request) []string { return names }, true)
}

func (s *Server) refuseFloodOf(next http.Handler, read func(*http.Request) []string, proxy bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if countCookies(r, read(r)) > maxAuthCookies {
			s.expireAuthCookies(w, r, proxy)
			http.Error(w, tooManyCookies, http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func countCookies(r *http.Request, names []string) int {
	n := 0
	for _, c := range r.Cookies() {
		for _, name := range names {
			if c.Name == name {
				n++
				break
			}
		}
	}
	return n
}

// expireAuthCookies expires the copies of ShellCN's cookies that ShellCN
// itself sets: host-only at "/", the configured public host, and the proxy
// cookie's connection path. Nothing is derived from the Host header, so the
// reply stays a few headers whatever the request. Copies planted on a parent
// domain or a deeper path are out of reach; the error asks the user to clear
// the site's cookies. The __Host- session is never expired: it cannot be
// planted, so it is the user's real sign-in.
func (s *Server) expireAuthCookies(w http.ResponseWriter, r *http.Request, proxy bool) {
	secure := isTLS(r)
	expire := func(name, path, domain string) {
		http.SetCookie(w, &http.Cookie{
			Name: name, Path: path, Domain: domain, MaxAge: -1,
			HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode,
		})
	}
	session := auth.SessionCookieNameFor(false)
	expire(session, "/", "")
	if host := s.publicCookieDomain(); host != "" {
		expire(session, "/", host)
	}
	if proxy {
		expire(auth.ProxyCookieName, "/", "")
		if path := proxyCookiePathOf(r.URL.EscapedPath()); path != "" {
			expire(auth.ProxyCookieName, path, "")
		}
	}
}

// publicCookieDomain is the configured public host, when it can carry a
// cookie Domain attribute.
func (s *Server) publicCookieDomain() string {
	u := s.deps.PublicURL
	if u == nil {
		return ""
	}
	host := u.Hostname()
	if host == "" || net.ParseIP(host) != nil {
		return ""
	}
	return host
}

// proxyCookiePathOf is the path the proxy cookie of the connection that path
// is under was set at, or "" outside a connection's proxy.
func proxyCookiePathOf(path string) string {
	rest, ok := strings.CutPrefix(path, "/api/connections/")
	if !ok {
		return ""
	}
	id, tail, ok := strings.Cut(rest, "/")
	if !ok || id == "" || (tail != "proxy" && !strings.HasPrefix(tail, "proxy/")) {
		return ""
	}
	return "/api/connections/" + id + "/proxy/"
}
