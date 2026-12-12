package server

import (
	"mime"
	"net/http"
)

// crossOriginGuard refuses state-changing browser requests that do not come
// from the app's own origin. Proxied apps are same-site with the app, so
// SameSite cookies alone would let one of them log the user in as someone else
// or drive any endpoint that needs no CSRF token.
func crossOriginGuard() func(http.Handler) http.Handler {
	cop := http.NewCrossOriginProtection()
	// Requests relayed from a peer instance carry the proxied app's own
	// headers; the proxy origin checks those itself.
	cop.AddInsecureBypassPattern("/api/connections/{id}/proxy/")
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusForbidden, errorEnvelope{Error: "cross-origin request refused"})
	}))
	return cop.Handler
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
