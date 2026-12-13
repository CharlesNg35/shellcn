package config

import (
	"strings"
	"testing"
)

func TestPublicURLHostIsWhatBrowsersSend(t *testing.T) {
	cases := map[string]string{
		"https://Bücher.Example":        "xn--bcher-kva.example",
		"https://bücher.example:8443":   "xn--bcher-kva.example:8443",
		"https://ShellCN.Example.com":   "shellcn.example.com",
		"https://[::1]:443":             "[::1]:443",
		"https://[::1]":                 "[::1]",
		"http://10.0.0.5:8080":          "10.0.0.5:8080",
		"https://xn--bcher-kva.example": "xn--bcher-kva.example",
	}
	for raw, want := range cases {
		u, err := ServerConfig{PublicURL: raw}.ParsedPublicURL()
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if u.Host != want {
			t.Errorf("%s: host = %q, want %q", raw, u.Host, want)
		}
	}
}

func TestPublicURLRefusesATrailingDot(t *testing.T) {
	for _, raw := range []string{"https://shellcn.example.com.", "https://shellcn.example.com.:443"} {
		_, err := ServerConfig{PublicURL: raw}.ParsedPublicURL()
		if err == nil || !strings.Contains(err.Error(), "trailing dot") {
			t.Errorf("%s: err = %v, want a trailing-dot error", raw, err)
		}
	}
}
