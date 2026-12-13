package webproxy_test

import (
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

func TestForwardedHeadersAreBelievedOnlyFromTrustedPeers(t *testing.T) {
	for _, tc := range []struct {
		peer                    string
		wantIP, wantHost, proto string
	}{
		{"203.0.113.5:4000", "203.0.113.5", "app.example", "http"},
		{"100.64.0.1:4000", "100.64.0.1", "app.example", "http"},
		{"@", "", "app.example", "http"},
		{"/run/shellcn.sock", "", "app.example", "http"},
		{"", "", "app.example", "http"},
		{"10.0.0.2:4000", "198.51.100.7", "public.example", "https"},
		{"[::1]:4000", "198.51.100.7", "public.example", "https"},
		{webproxy.BrokerPeer, "198.51.100.7", "public.example", "https"},
	} {
		r := httptest.NewRequest("GET", "http://app.example/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Forwarded-For", "198.51.100.7, 10.0.0.9")
		r.Header.Set("X-Forwarded-Host", "public.example")
		r.Header.Set("X-Forwarded-Proto", "https")
		if got := webproxy.ClientIP(r); got != tc.wantIP {
			t.Errorf("peer %q: ClientIP = %q, want %q", tc.peer, got, tc.wantIP)
		}
		if got := webproxy.ClientHost(r); got != tc.wantHost {
			t.Errorf("peer %q: ClientHost = %q, want %q", tc.peer, got, tc.wantHost)
		}
		if got := webproxy.ClientProto(r); got != tc.proto {
			t.Errorf("peer %q: ClientProto = %q, want %q", tc.peer, got, tc.proto)
		}
	}
}

func TestTrustedProxiesCanBeNarrowedOrWidened(t *testing.T) {
	t.Cleanup(func() { webproxy.SetTrustedProxies(nil) })
	peer := func(addr string) bool {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = addr
		return webproxy.TrustedPeer(r)
	}
	if !peer("[fe80::1%eth0]:1") || !peer("[::ffff:10.0.0.1]:1") || peer("100.64.0.1:1") {
		t.Fatal("default trust: want link-local and mapped private trusted, CGNAT untrusted")
	}

	webproxy.SetTrustedProxies([]netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("127.0.0.1/32")})
	if !peer("100.64.0.1:1") || !peer("127.0.0.1:1") {
		t.Fatal("a configured network is not trusted")
	}
	if peer("10.0.0.2:1") || peer("[::1]:1") {
		t.Fatal("networks outside the configured list are still trusted")
	}
	if !peer(webproxy.BrokerPeer) {
		t.Fatal("the broker conn must stay trusted")
	}

	webproxy.SetTrustedProxies([]netip.Prefix{})
	if peer("127.0.0.1:1") || peer("10.0.0.2:1") || !peer(webproxy.BrokerPeer) {
		t.Fatal("an empty list must trust no proxy, only the broker")
	}
}
