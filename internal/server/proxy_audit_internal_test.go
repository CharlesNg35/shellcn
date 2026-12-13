package server

import "testing"

func TestAuditProxyPathRedactsTokensAndBoundsLength(t *testing.T) {
	cases := map[string]string{
		"/reset/a8F3kQ9zL2mN7pR4tV6wX1yB/confirm": "/reset/[redacted]/confirm",
		"/assets/HomeView-COpUkYQk.js":            "/assets/HomeView-COpUkYQk.js",
		"/api/v1/items/42":                        "/api/v1/items/42",
	}
	for in, want := range cases {
		if got := auditProxyPath(in); got != want {
			t.Errorf("auditProxyPath(%q) = %q, want %q", in, got, want)
		}
	}
	long := "/" + string(make([]byte, 0))
	for range 400 {
		long += "a/"
	}
	if got := auditProxyPath(long); len([]rune(got)) != proxyAuditPathLimit+1 {
		t.Errorf("long path kept %d runes, want %d", len([]rune(got)), proxyAuditPathLimit+1)
	}
}
