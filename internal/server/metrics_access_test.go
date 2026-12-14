package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/telemetry"
)

func TestMainListenerServesMetricsOnlyWithTheScrapeToken(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) {
		d.Metrics = telemetry.NewMetrics()
		d.MetricsToken = "scrape-secret"
	})
	handler := h.srv.Handler()
	cases := []struct {
		name, remote string
		headers      map[string]string
		want         int
	}{
		{"same host, no token", "127.0.0.1:5000", nil, http.StatusUnauthorized},
		{"same host over IPv6, no token", "[::1]:5000", nil, http.StatusUnauthorized},
		{"proxy forwarding a public client", "127.0.0.1:5000", map[string]string{"X-Forwarded-For": "203.0.113.9"}, http.StatusUnauthorized},
		{"client-supplied loopback ahead of the real address", "127.0.0.1:5000", map[string]string{"X-Forwarded-For": "127.0.0.1, 203.0.113.9"}, http.StatusUnauthorized},
		{"client Forwarded passed through beside a real XFF", "127.0.0.1:5000", map[string]string{"Forwarded": "for=127.0.0.1", "X-Forwarded-For": "203.0.113.9"}, http.StatusUnauthorized},
		{"client X-Real-IP with no other header", "127.0.0.1:5000", map[string]string{"X-Real-IP": "127.0.0.1"}, http.StatusUnauthorized},
		{"proxy that adds no header", "127.0.0.1:5000", nil, http.StatusUnauthorized},
		{"wrong token", "203.0.113.9:5000", map[string]string{"Authorization": "Bearer nope"}, http.StatusUnauthorized},
		{"remote scraper with the token", "203.0.113.9:5000", map[string]string{"Authorization": "Bearer scrape-secret"}, http.StatusOK},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.RemoteAddr = c.remote
		for k, v := range c.headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: want %d, got %d", c.name, c.want, rec.Code)
		}
	}
}

func TestMetricsWithoutATokenRefuseEveryBearer(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.Metrics = telemetry.NewMetrics() })
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()
	h.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("an empty configured token must not admit anyone: got %d", rec.Code)
	}
}

func TestMetricsListenerServesScrapesWithoutAToken(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.Metrics = telemetry.NewMetrics() })
	srv := httptest.NewServer(h.srv.MetricsHandler(false))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics listener: got %d", resp.StatusCode)
	}
	other, err := http.Get(srv.URL + "/api/auth/me")
	if err != nil {
		t.Fatal(err)
	}
	_ = other.Body.Close()
	if other.StatusCode != http.StatusNotFound {
		t.Fatalf("the metrics listener must serve /metrics alone, /api answered %d", other.StatusCode)
	}
}

func TestMetricsListenerIsOffWithoutMetrics(t *testing.T) {
	h := newHarness(t)
	if h.srv.MetricsHandler(false) != nil {
		t.Fatal("no metrics registry means no metrics listener")
	}
}

func TestExposedMetricsListenerAsksForTheToken(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) {
		d.Metrics = telemetry.NewMetrics()
		d.MetricsToken = "scrape-secret"
	})
	handler := h.srv.MetricsHandler(true)
	for _, c := range []struct {
		auth string
		want int
	}{{"", http.StatusUnauthorized}, {"Bearer nope", http.StatusUnauthorized}, {"Bearer scrape-secret", http.StatusOK}} {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.RemoteAddr = "10.0.0.8:5000"
		if c.auth != "" {
			req.Header.Set("Authorization", c.auth)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("Authorization %q: want %d, got %d", c.auth, c.want, rec.Code)
		}
	}
}
