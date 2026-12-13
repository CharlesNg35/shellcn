package server

import (
	"net/http"
	"testing"
)

func TestClientIPPrefersTheProxysXForwardedForOverAPassedThroughForwarded(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "10.0.1.8:42512"
	req.Header.Set("Forwarded", `for="127.0.0.1";proto=https`)
	req.Header.Set("X-Forwarded-For", "198.51.100.10")

	if got := clientIP(req); got != "198.51.100.10" {
		t.Fatalf("clientIP = %q, want the X-Forwarded-For client", got)
	}

	req.Header.Del("X-Forwarded-For")
	req.Header.Set("Forwarded", `for="203.0.113.24";proto=https`)
	if got := clientIP(req); got != "203.0.113.24" {
		t.Fatalf("clientIP = %q, want the Forwarded client when it is the only chain", got)
	}
}

func TestClientIPUsesXForwardedForFromTrustedProxy(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "127.0.0.1:42512"
	req.Header.Set("X-Forwarded-For", "203.0.113.24, 10.0.1.8")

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
	req.RemoteAddr = "10.0.1.8:42512"
	if got := requestHost(req); got != "proxy.example" || !isTLS(req) {
		t.Fatalf("trusted proxy: host %q tls %v", got, isTLS(req))
	}
}
