package server

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// requireMetricsToken admits a /metrics scrape on the main listener only with
// the configured bearer token. Addresses are never consulted: behind a reverse
// proxy on the same host every request comes from loopback, and forwarding
// headers can be written by the client.
func (s *Server) requireMetricsToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.metricsTokenMatches(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
		http.Error(w, "scrape the metrics listener (server.metrics_addr) or send the scrape token", http.StatusUnauthorized)
	})
}

func (s *Server) metricsTokenMatches(r *http.Request) bool {
	token := s.deps.MetricsToken
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token != "" && ok && subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

// MetricsHandler serves /metrics alone, for the dedicated metrics listener,
// which binds loopback by default so no proxy route reaches it. A listener on
// another address asks for the scrape token like the main listener. It is nil
// when metrics are off.
func (s *Server) MetricsHandler(requireToken bool) http.Handler {
	if s.deps.Metrics == nil {
		return nil
	}
	h := s.deps.Metrics.Handler()
	if requireToken {
		h = s.requireMetricsToken(h)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", h)
	return mux
}
