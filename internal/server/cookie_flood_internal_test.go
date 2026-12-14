package server

import "testing"

func TestTheProxyCookieIsExpiredAtItsConnectionsPathOnly(t *testing.T) {
	for path, want := range map[string]string{
		"/api/connections/c1/proxy":         "/api/connections/c1/proxy/",
		"/api/connections/c1/proxy/app/a/b": "/api/connections/c1/proxy/",
		"/api/connections/c%2F1/proxy/x":    "/api/connections/c%2F1/proxy/",
		"/api/connections/c1/proxyish":      "",
		"/api/connections//proxy/":          "",
		"/api/auth/me":                      "",
		"/":                                 "",
	} {
		if got := proxyCookiePathOf(path); got != want {
			t.Errorf("proxyCookiePathOf(%q) = %q, want %q", path, got, want)
		}
	}
}
