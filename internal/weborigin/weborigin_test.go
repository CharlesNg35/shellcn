package weborigin_test

import (
	"testing"

	"github.com/charlesng35/shellcn/internal/weborigin"
)

func TestParseNormalisesOrigins(t *testing.T) {
	cases := map[string]string{
		"https://App.Example.COM":      "https://app.example.com:443",
		"https://app.example.com.:443": "https://app.example.com:443",
		"HTTP://app.example.com":       "http://app.example.com:80",
		"http://app.example.com:8080":  "http://app.example.com:8080",
		"https://[::1]":                "https://[::1]:443",
	}
	for raw, want := range cases {
		if o, ok := weborigin.Parse(raw); !ok || o.String() != want {
			t.Errorf("Parse(%q) = %v, %v; want %q", raw, o, ok, want)
		}
	}
	for _, bad := range []string{"", "null", "ftp://x.example.com", "https://"} {
		if _, ok := weborigin.Parse(bad); ok {
			t.Errorf("Parse(%q) should fail", bad)
		}
	}
}

func TestUnderNeedsTheSameSchemeAndPort(t *testing.T) {
	parent, _ := weborigin.Parse("https://proxy.example.com")
	for raw, want := range map[string]bool{
		"https://c1.proxy.example.com":      true,
		"https://C1.Proxy.Example.com.":     true,
		"http://c1.proxy.example.com":       false,
		"https://c1.proxy.example.com:8443": false,
		"https://proxy.example.com":         false,
		"https://evilproxy.example.com":     false,
	} {
		o, _ := weborigin.Parse(raw)
		if got := o.Under(parent); got != want {
			t.Errorf("%s under %s = %v, want %v", raw, parent, got, want)
		}
	}
}

func TestSerializedDropsDefaultPorts(t *testing.T) {
	cases := map[string]string{
		"https://App.Example.com:443":  "https://app.example.com",
		"http://app.example.com:80":    "http://app.example.com",
		"http://app.example.com:443":   "http://app.example.com:443",
		"https://app.example.com:8443": "https://app.example.com:8443",
		"https://[::1]:443":            "https://[::1]",
	}
	for raw, want := range cases {
		o, ok := weborigin.Parse(raw)
		if got := o.Serialized(); !ok || got != want {
			t.Errorf("Parse(%q).Serialized() = %q, want %q", raw, got, want)
		}
	}
}
