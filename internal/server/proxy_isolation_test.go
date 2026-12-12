package server_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestConnectionProxyConfinesUpstreamPages(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodGet, "/api/connections/c-op/proxy/services/default/app/80/", "op", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("proxy: want 200, got %d (%s)", resp.Status, resp.Body)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	scope := "/api/connections/c-op/proxy/"
	for _, want := range []string{"connect-src ", "frame-src ", "worker-src ", "form-action ", "object-src 'none'"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("policy %q lacks %q", csp, want)
		}
	}
	for _, directive := range strings.Split(csp, ";") {
		fields := strings.Fields(directive)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "connect-src", "frame-src", "child-src", "worker-src", "form-action", "base-uri":
			if !strings.HasSuffix(fields[1], scope) {
				t.Fatalf("%s allows %q, want only the connection proxy prefix", fields[0], fields[1])
			}
			for _, src := range fields[2:] {
				if src != "data:" && src != "blob:" {
					t.Fatalf("%s allows extra source %q", fields[0], src)
				}
			}
		case "sandbox":
			if strings.Contains(directive, "allow-popups") || strings.Contains(directive, "allow-top-navigation") {
				t.Fatalf("sandbox %q lets the page escape its policy", directive)
			}
		}
	}
	if got := resp.Header.Get("Cross-Origin-Opener-Policy"); got != "same-origin" {
		t.Fatalf("COOP = %q, want same-origin", got)
	}
}
