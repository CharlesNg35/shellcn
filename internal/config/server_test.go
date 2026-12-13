package config_test

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/charlesng35/shellcn/internal/config"
)

func TestTrustedProxiesParsing(t *testing.T) {
	got, err := config.ServerConfig{TrustedProxies: []string{"100.64.0.0/10", " 203.0.113.7 ", "2001:db8::/32", "10.1.2.3/8", ""}}.ParsedTrustedProxies()
	want := []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("203.0.113.7/32"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("10.0.0.0/8"),
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
	if got, err := (config.ServerConfig{}).ParsedTrustedProxies(); got != nil || err != nil {
		t.Fatalf("empty list: got %v, %v; want nil so the defaults apply", got, err)
	}
	if _, err := (config.ServerConfig{TrustedProxies: []string{"proxy.example.com"}}).ParsedTrustedProxies(); err == nil {
		t.Fatal("a host name should be rejected")
	}
}

func TestTrustedProxiesNoneTrustsNoProxy(t *testing.T) {
	got, err := config.ServerConfig{TrustedProxies: []string{"None"}}.ParsedTrustedProxies()
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %#v, %v; want an empty, non-nil list", got, err)
	}
	if _, err := (config.ServerConfig{TrustedProxies: []string{"none", "127.0.0.1"}}).ParsedTrustedProxies(); err == nil {
		t.Fatal("none combined with an address should be rejected")
	}
}

func TestPublicURLParsing(t *testing.T) {
	got, err := config.ServerConfig{PublicURL: "https://shellcn.example.com/"}.ParsedPublicURL()
	if err != nil || got.String() != "https://shellcn.example.com" {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := (config.ServerConfig{PublicURL: "HTTPS://ShellCN.Example.com:8443"}).ParsedPublicURL(); err != nil || got.String() != "https://shellcn.example.com:8443" {
		t.Fatalf("mixed case: got %v, %v; want it lower-cased like a browser Origin", got, err)
	}
	if got, err := (config.ServerConfig{}).ParsedPublicURL(); got != nil || err != nil {
		t.Fatalf("empty: got %v, %v", got, err)
	}
	for _, bad := range []string{"shellcn.example.com", "ftp://x.example.com", "https://x.example.com/app", "https://u@x.example.com", "https://x.example.com/?a=1"} {
		if _, err := (config.ServerConfig{PublicURL: bad}).ParsedPublicURL(); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestTrustedProxiesFromEnvironment(t *testing.T) {
	t.Setenv("SHELLCN_SERVER_TRUSTED_PROXIES", "100.64.0.0/10,127.0.0.1")
	t.Setenv("SHELLCN_SERVER_PUBLIC_URL", "https://shellcn.example.com")
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := cfg.Server.ParsedTrustedProxies()
	if len(got) != 2 || got[0] != netip.MustParsePrefix("100.64.0.0/10") {
		t.Fatalf("trusted proxies from env = %v (raw %q)", got, cfg.Server.TrustedProxies)
	}
	if cfg.Server.PublicURL != "https://shellcn.example.com" {
		t.Fatalf("public url from env = %q", cfg.Server.PublicURL)
	}
}
