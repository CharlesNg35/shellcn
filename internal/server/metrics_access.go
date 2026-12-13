package server

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// requireMetricsAccess keeps /metrics (runtime, session and route counters)
// off the network: it answers a request whose peer and forwarded client are
// both loopback, or one bearing the configured scrape token.
func (s *Server) requireMetricsAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.metricsTokenMatches(r) || (isLoopbackRequestHost(r.RemoteAddr) && isLoopbackRequestHost(clientIP(r))) {
			next.ServeHTTP(w, r)
			return
		}
		http.Error(w, "metrics are available on localhost or with the scrape token", http.StatusForbidden)
	})
}

func (s *Server) metricsTokenMatches(r *http.Request) bool {
	token := s.deps.MetricsToken
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token != "" && ok && subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}
