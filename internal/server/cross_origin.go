package server

import (
	"mime"
	"net/http"
)

// crossOriginGuard refuses state-changing browser requests that do not come
// from the origin they are sent to. Proxied apps are same-site with the app and
// with each other, so SameSite cookies alone would let one of them log the user
// in as someone else, drive any endpoint that needs no CSRF token, or post into
// another connection's proxied app. Requests whose Origin is one of trusted, or
// matching bypass, are left alone.
func crossOriginGuard(trusted []string, bypass ...string) func(http.Handler) http.Handler {
	cop := http.NewCrossOriginProtection()
	for _, origin := range trusted {
		_ = cop.AddTrustedOrigin(origin)
	}
	for _, pattern := range bypass {
		cop.AddInsecureBypassPattern(pattern)
	}
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusForbidden, errorEnvelope{Error: "cross-origin request refused"})
	}))
	return cop.Handler
}

// sameOriginNavigation reports whether a browser request came from the app
// itself or from the user (address bar, bookmark). Cross-origin protection lets
// GET through, so routes whose GET still acts on a target (such as a backup
// that runs a helper container) check this to stay out of reach of a proxied
// page on the same site. Requests without the header are not from a browser.
func sameOriginNavigation(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	default:
		return false
	}
}

// requireJSONBody refuses a body that is not declared as JSON. A page on
// another origin can only send JSON with a CORS preflight, which the app never
// grants, so this keeps public endpoints out of reach of simple requests even
// from a browser that sends no Origin or Sec-Fetch-Site.
func requireJSONBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
			writeJSON(w, http.StatusUnsupportedMediaType, errorEnvelope{Error: "request body must be application/json"})
			return
		}
		next.ServeHTTP(w, r)
	})
}
