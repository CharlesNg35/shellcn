package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/telemetry"
)

func TestMetricsAreLocalUnlessTheScrapeTokenIsSent(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) {
		d.Metrics = telemetry.NewMetrics()
		d.MetricsToken = "scrape-secret"
	})
	handler := h.srv.Handler()
	get := func(remote, forwarded, authz string) int {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.RemoteAddr = remote
		if forwarded != "" {
			req.Header.Set("X-Forwarded-For", forwarded)
		}
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	cases := []struct {
		name, remote, forwarded, authz string
		want                           int
	}{
		{"same host", "127.0.0.1:5000", "", "", http.StatusOK},
		{"same host over IPv6", "[::1]:5000", "", "", http.StatusOK},
		{"LAN client", "10.0.0.7:5000", "", "", http.StatusForbidden},
		{"LAN client claiming loopback", "10.0.0.7:5000", "127.0.0.1", "", http.StatusForbidden},
		{"public client behind a local proxy", "127.0.0.1:5000", "203.0.113.9", "", http.StatusForbidden},
		{"remote scraper with the token", "203.0.113.9:5000", "", "Bearer scrape-secret", http.StatusOK},
		{"remote scraper with a wrong token", "203.0.113.9:5000", "", "Bearer nope", http.StatusForbidden},
	}
	for _, c := range cases {
		if got := get(c.remote, c.forwarded, c.authz); got != c.want {
			t.Errorf("%s: want %d, got %d", c.name, c.want, got)
		}
	}
}

func TestMetricsWithoutATokenRefuseEveryBearer(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.Metrics = telemetry.NewMetrics() })
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.RemoteAddr = "203.0.113.9:5000"
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()
	h.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("an empty configured token must not admit anyone: got %d", rec.Code)
	}
}
