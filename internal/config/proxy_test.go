package config_test

import (
	"testing"

	"github.com/charlesng35/shellcn/internal/config"
)

func TestProxyOriginParsing(t *testing.T) {
	for raw, want := range map[string]config.ProxyOrigin{
		"https://proxy.example.com":    {Scheme: "https", Host: "proxy.example.com"},
		"https://*.Proxy.example.com/": {Scheme: "https", Host: "proxy.example.com", Wildcard: true},
		"http://127.0.0.1:9000":        {Scheme: "http", Host: "127.0.0.1:9000"},
	} {
		got, err := config.ProxyConfig{Origin: raw}.ParsedOrigin()
		if err != nil || got == nil || *got != want {
			t.Errorf("%q: got %+v, %v; want %+v", raw, got, err, want)
		}
	}
	for _, bad := range []string{"proxy.example.com", "ftp://p.example.com", "https://p.example.com/app", "https://a.*.example.com", "https://u@p.example.com", "https://*."} {
		if _, err := (config.ProxyConfig{Origin: bad}).ParsedOrigin(); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
	if got, err := (config.ProxyConfig{}).ParsedOrigin(); got != nil || err != nil {
		t.Errorf("empty origin: got %+v, %v", got, err)
	}
}

func TestProxyListenAddrDefaultsToNextPort(t *testing.T) {
	if got, _ := (config.ProxyConfig{}).ListenAddr(":8081"); got != ":8082" {
		t.Errorf("default proxy addr = %q, want :8082", got)
	}
	if got, _ := (config.ProxyConfig{}).ListenAddr("127.0.0.1:3081"); got != "127.0.0.1:3082" {
		t.Errorf("default proxy addr = %q", got)
	}
	if got, _ := (config.ProxyConfig{Addr: ":9999"}).ListenAddr(":8081"); got != ":9999" {
		t.Errorf("explicit proxy addr = %q", got)
	}
	if _, err := (config.ProxyConfig{}).ListenAddr(":65535"); err == nil {
		t.Error("port overflow should require an explicit proxy.addr")
	}
}
