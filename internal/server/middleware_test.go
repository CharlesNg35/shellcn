package server

import (
	"net/http"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

func TestClientIPReadsOnlyTheConfiguredHeader(t *testing.T) {
	t.Cleanup(func() { webproxy.SetClientIPHeader("") })
	req, err := http.NewRequest(http.MethodGet, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "127.0.0.1:42512"
	req.Header.Set("Forwarded", `for="203.0.113.24";proto=https`)
	req.Header.Set("X-Forwarded-For", "198.51.100.10")

	if got := clientIP(req); got != "198.51.100.10" {
		t.Fatalf("clientIP = %q, want the X-Forwarded-For client by default", got)
	}
	webproxy.SetClientIPHeader(webproxy.HeaderForwarded)
	if got := clientIP(req); got != "203.0.113.24" {
		t.Fatalf("clientIP = %q, want the Forwarded client when that header is configured", got)
	}
}

func TestPrivateNetworkPeersAreNotProxiesByDefault(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "172.17.0.3:42512"
	req.Header.Set("X-Forwarded-For", "203.0.113.24")
	if got := clientIP(req); got != "172.17.0.3" {
		t.Fatalf("clientIP = %q: a container-bridge client must not choose its own address", got)
	}
}

func TestClientIPUsesXForwardedForFromTrustedProxy(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "127.0.0.1:42512"
	req.Header.Set("X-Forwarded-For", "203.0.113.24, 127.0.0.2")

	if got := clientIP(req); got != "203.0.113.24" {
		t.Fatalf("clientIP = %q, want the first untrusted hop from the right", got)
	}
}

func TestClientIPIgnoresForwardedHeaderFromPublicPeer(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "198.51.100.10:42512"
	req.Header.Set("X-Forwarded-For", "203.0.113.24")

	if got := clientIP(req); got != "198.51.100.10" {
		t.Fatalf("clientIP = %q, want direct peer", got)
	}
}

func TestHostAndSchemeIgnoreForwardedHeadersFromPublicPeer(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "http://app.example/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "198.51.100.10:42512"
	req.Header.Set("X-Forwarded-Host", "proxy.example")
	req.Header.Set("X-Forwarded-Proto", "https")
	if got := requestHost(req); got != "app.example" {
		t.Fatalf("requestHost = %q, want the request's own host", got)
	}
	if isTLS(req) {
		t.Fatal("isTLS believed a public peer's X-Forwarded-Proto")
	}
	req.RemoteAddr = "127.0.0.1:42512"
	if got := requestHost(req); got != "proxy.example" || !isTLS(req) {
		t.Fatalf("trusted proxy: host %q tls %v", got, isTLS(req))
	}
}
