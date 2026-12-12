package webproxy_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

func TestServeNeverForwardsGatewayCredentials(t *testing.T) {
	var gotCookie, gotCSRF string
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotCookie = r.Header.Get("Cookie")
		gotCSRF = r.Header.Get("X-CSRF-Token")
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Add("Cookie", "shellcn_session=jwt; app_sid=one")
	req.Header.Add("Cookie", "__Host-shellcn_session=jwt2; theme=dark; SHELLCN_Other=x; __SECURE-shellcn_session=jwt3")
	req.Header.Add("Cookie", webproxy.PrefixCookieName+"=marker")
	req.Header.Set("X-CSRF-Token", "csrf")
	webproxy.Serve(httptest.NewRecorder(), req, webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})

	if gotCookie != "app_sid=one; theme=dark" {
		t.Errorf("upstream Cookie = %q, want only the app's own cookies", gotCookie)
	}
	if gotCSRF != "" {
		t.Errorf("upstream received the gateway CSRF header %q", gotCSRF)
	}
}

func TestStripGatewayCookiesKeepsNamedAndDropsEmptyHeader(t *testing.T) {
	h := http.Header{}
	h.Set("Cookie", "shellcn_session=a; "+webproxy.PrefixCookieName+"=m")
	h.Set("X-CSRF-Token", "t")
	webproxy.StripGatewayCookies(h, webproxy.PrefixCookieName)
	if got := h.Get("Cookie"); got != webproxy.PrefixCookieName+"=m" {
		t.Errorf("Cookie = %q", got)
	}
	if h.Get("X-CSRF-Token") != "" {
		t.Error("CSRF header kept")
	}
	h.Set("Cookie", "shellcn_session=a")
	webproxy.StripGatewayCookies(h)
	if _, ok := h["Cookie"]; ok {
		t.Errorf("an emptied Cookie header must be removed, got %q", h.Values("Cookie"))
	}
}

// An upstream must not plant gateway cookies on the gateway origin (cookie
// tossing): they are dropped, the app's own cookies stay.
func TestServeDropsUpstreamGatewayCookies(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "shellcn_session=evil; Path=/api/auth")
		w.Header().Add("Set-Cookie", "__Host-shellcn_session=evil; Path=/; Secure")
		w.Header().Add("Set-Cookie", webproxy.PrefixCookieName+"=evil; Path=/")
		w.Header().Add("Set-Cookie", "=shellcn_session=evil; Path=/")
		w.Header().Add("Set-Cookie", "__HOST-shellcn_session=evil; Path=/; Secure")
		w.Header().Add("Set-Cookie", "app_sid=ok; Path=/")
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})
	var app bool
	for _, line := range rec.Header().Values("Set-Cookie") {
		if strings.Contains(line, "evil") {
			t.Errorf("upstream planted a gateway cookie: %q", line)
		}
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "app_sid" && c.Path == "/proxy/x" {
			app = true
		}
	}
	if !app {
		t.Errorf("the app's own cookie was lost: %q", rec.Header().Values("Set-Cookie"))
	}
}

func TestServeReadsPrefixMarkerFromContext(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><head></head><body></body></html>"))
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	other := "/api/connections/other/proxy/"
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(webproxy.WithPrefixMarker(req.Context(), url.QueryEscape(other)))
	rec := httptest.NewRecorder()
	webproxy.Serve(rec, req, webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/api/connections/c1/proxy/",
	})
	for _, c := range rec.Result().Cookies() {
		if c.Name == webproxy.PrefixCookieName {
			if got, _ := url.QueryUnescape(c.Value); !strings.Contains(got, other) {
				t.Fatalf("marker %q lost the prefix passed through the context", got)
			}
			return
		}
	}
	t.Fatal("no prefix marker set")
}
