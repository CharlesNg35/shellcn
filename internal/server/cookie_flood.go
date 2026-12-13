package server

import (
	"net/http"

	"github.com/charlesng35/shellcn/internal/auth"
)

// maxAuthCookies bounds the session and proxy cookies one request may carry.
// A browser sends at most one of each per path, so more means a page on the
// same site planted them (cookie tossing or bombing). Each candidate costs a
// session lookup or a MAC check, and while they stay the victim cannot use
// the site, so the request is refused and the browser told to drop the site's
// cookies, which signs the user out but ends the attack.
const maxAuthCookies = 16

func refuseCookieFlood(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if countAuthCookies(r) > maxAuthCookies {
			w.Header().Set("Clear-Site-Data", `"cookies"`)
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
