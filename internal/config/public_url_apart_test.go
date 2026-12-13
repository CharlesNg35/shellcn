package config

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/charlesng35/shellcn/internal/auth"
)

func TestPublicURLMustNotBeServedByTheProxyOrigin(t *testing.T) {
	cases := []struct {
		public, origin, serverAddr, proxyAddr string
		ok                                    bool
	}{
		{"https://shellcn.example.com", "https://*.proxy.example.com", ":8081", "", true},
		{"https://proxy.example.com", "https://*.proxy.example.com", ":8081", "", true},
		{"https://c1a2b3.proxy.example.com", "https://*.proxy.example.com", ":8081", "", false},
		{"https://C1A2B3.Proxy.Example.com:443", "https://*.proxy.example.com", ":8081", "", false},
		{"https://c1a2b3.proxy.example.com.", "https://*.proxy.example.com", ":8081", "", false},
		{"https://proxy.example.com.", "https://proxy.example.com", ":8081", "", false},
		{"http://c1.proxy.example.com", "https://*.proxy.example.com", ":8081", "", true},
		{"https://c1.proxy.example.com:8443", "https://*.proxy.example.com", ":8081", "", true},
		{"https://proxy.example.com", "https://proxy.example.com", ":8081", "", false},
		{"http://proxy.example.com", "https://proxy.example.com", ":8081", "", true},
		{"https://shellcn.example.com", "https://proxy.example.com", ":8081", "", true},
		{"http://10.0.0.5:8082", "", ":8081", "", false},
		{"http://10.0.0.5:9000", "", ":8081", ":9000", false},
		{"http://10.0.0.5:8081", "", ":8081", "", true},
		{"https://shellcn.example.com", "", ":8081", "", true},
		{"", "https://*.proxy.example.com", ":8081", "", true},
	}
	for _, tc := range cases {
		c := Config{
			Server: ServerConfig{Addr: tc.serverAddr, PublicURL: tc.public},
			Proxy:  ProxyConfig{Origin: tc.origin, Addr: tc.proxyAddr},
		}
		if err := c.checkPublicURLApart(); (err == nil) != tc.ok {
			t.Errorf("public %q, proxy origin %q, proxy addr %q: err = %v, want ok=%v", tc.public, tc.origin, tc.proxyAddr, err, tc.ok)
		}
	}
}

// A public URL may share a host with proxied apps when its scheme or port
// differs: startup accepts it, and the WebSocket origin check, which compares
// whole origins too, must not let the proxied origin through.
func TestPublicURLAcceptedBesideTheProxyIsNotTrustedForIt(t *testing.T) {
	cases := []struct {
		name                        string
		public, origin, proxyAddr   string
		proxiedOrigin, publicOrigin string
	}{
		{"http public, https proxy on the same host", "http://proxy.example.com", "https://proxy.example.com", "", "https://proxy.example.com", "http://proxy.example.com"},
		{"http public under an https wildcard", "http://c1.proxy.example.com", "https://*.proxy.example.com", "", "https://c1.proxy.example.com", "http://c1.proxy.example.com"},
		{"https public, proxy listener on :80", "https://x.example.com", "", ":80", "https://x.example.com:80", "https://x.example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Config{
				Server: ServerConfig{Addr: ":8081", PublicURL: tc.public},
				Proxy:  ProxyConfig{Origin: tc.origin, Addr: tc.proxyAddr},
			}
			if err := c.checkPublicURLApart(); err != nil {
				t.Fatalf("startup refused a distinct origin: %v", err)
			}
			public, _ := c.Server.ParsedPublicURL()
			allowed := []string{public.Scheme + "://" + public.Host}
			ws := func(origin string) bool {
				r := httptest.NewRequest(http.MethodGet, "/api/ws", nil)
				r.Host = "10.0.0.5:8081"
				r.Header.Set("Origin", origin)
				return auth.CheckWSOrigin(r, allowed)
			}
			if ws(tc.proxiedOrigin) {
				t.Fatalf("the proxied origin %s passed the WebSocket check", tc.proxiedOrigin)
			}
			if !ws(tc.publicOrigin) {
				t.Fatalf("the public origin %s was refused", tc.publicOrigin)
			}
		})
	}
}
