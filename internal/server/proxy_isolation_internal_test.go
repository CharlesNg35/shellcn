package server

import (
	"strings"
	"testing"
)

func TestProxyIsolationPolicyRejectsInjectedHost(t *testing.T) {
	policy := proxyIsolationPolicy("evil.test; script-src *", "/api/connections/c/proxy")
	if strings.Contains(policy, "evil") || !strings.Contains(policy, "connect-src 'none'") {
		t.Fatalf("policy accepted a hostile host: %q", policy)
	}
}
