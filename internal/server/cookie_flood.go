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
// the site, so the request is refused and ShellCN's own cookies are expired.
// Other cookies on the domain are left alone: another app's sign-in is not
// ShellCN's to end.
const maxAuthCookies = 16

func (s *Server) refuseCookieFlood(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if countAuthCookies(r) > maxAuthCookies {
			expireAuthCookies(w, r, s.secureRequest(r))
			http.Error(w, "too many ShellCN cookies for this site; they have been cleared, sign in again", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func countAuthCookies(r *http.Request) int {
	n := 0
	for _, c := range r.Cookies() {
		switch c.Name {
		case auth.ProxyCookieName, auth.SessionCookieNameFor(true), auth.SessionCookieNameFor(false):
			n++
		}
	}
	return n
}

// expireAuthCookies expires every copy of ShellCN's cookies this request could
// have carried: a cookie is sent only when its path is a prefix of the
// request path and its domain is the host or a parent of it, so one expiry per
// such path and domain reaches each planted copy. A __Host- cookie can only be
// host-only at "/".
func expireAuthCookies(w http.ResponseWriter, r *http.Request, secure bool) {
	expire := func(name, path, domain string) {
		http.SetCookie(w, &http.Cookie{
			Name: name, Path: path, Domain: domain, MaxAge: -1,
			HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode,
		})
	}
	if secure {
		expire(auth.SessionCookieNameFor(true), "/", "")
	}
	domains := append([]string{""}, parentDomains(r.Host)...)
	for _, path := range pathPrefixes(r.URL.Path) {
		for _, domain := range domains {
			expire(auth.SessionCookieNameFor(false), path, domain)
			expire(auth.ProxyCookieName, path, domain)
		}
	}
}

const maxCookiePathDepth = 8

// pathPrefixes are the cookie paths that match path: "/", then each segment
// prefix with and without its trailing slash, up to maxCookiePathDepth.
func pathPrefixes(path string) []string {
	out := []string{"/"}
	segments := strings.Split(strings.Trim(path, "/"), "/")
	prefix := ""
	for i, seg := range segments {
		if seg == "" || i == maxCookiePathDepth {
			break
		}
		prefix += "/" + seg
		out = append(out, prefix, prefix+"/")
	}
	return out
}

// parentDomains are the parent domains of host with at least two labels
// ("a.b.example.com" → "b.example.com", "example.com"); none for an IP.
func parentDomains(host string) []string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "" || net.ParseIP(strings.Trim(host, "[]")) != nil {
		return nil
	}
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	var out []string
	for i := 1; i+2 <= len(labels); i++ {
		out = append(out, strings.Join(labels[i:], "."))
	}
	return out
}
