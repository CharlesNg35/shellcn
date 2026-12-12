package config

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ProxyConfig places proxied web apps on an origin of their own, so their
// scripts never run same-origin with the app.
type ProxyConfig struct {
	// Origin is the public origin proxied apps are served from, such as
	// https://proxy.example.com, or https://*.proxy.example.com for one
	// subdomain per connection. Empty serves them on Addr's port of the host
	// the browser used for the app.
	Origin string `mapstructure:"origin"`
	// Addr is the proxy listener. Empty means the server port plus one.
	Addr string `mapstructure:"addr"`
}

// ProxyOrigin is a parsed ProxyConfig.Origin.
type ProxyOrigin struct {
	Scheme string
	// Host is the origin host and port; for a wildcard it is the parent the
	// per-connection label is prepended to.
	Host     string
	Wildcard bool
}

// ParsedOrigin validates Origin; nil means no dedicated origin is configured.
func (c ProxyConfig) ParsedOrigin() (*ProxyOrigin, error) {
	raw := strings.TrimSpace(c.Origin)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, fmt.Errorf("config: proxy.origin must be a bare http(s) origin, got %q", raw)
	}
	host := strings.ToLower(u.Host)
	wildcard := strings.HasPrefix(host, "*.")
	if wildcard {
		host = strings.TrimPrefix(host, "*.")
	}
	if strings.Contains(host, "*") || strings.HasPrefix(host, ".") || host == "" {
		return nil, fmt.Errorf("config: proxy.origin wildcard must be a leading *. label, got %q", raw)
	}
	return &ProxyOrigin{Scheme: u.Scheme, Host: host, Wildcard: wildcard}, nil
}

// ListenAddr resolves the proxy listener, defaulting to serverAddr's port + 1.
func (c ProxyConfig) ListenAddr(serverAddr string) (string, error) {
	if addr := strings.TrimSpace(c.Addr); addr != "" {
		return addr, nil
	}
	host, port, err := net.SplitHostPort(serverAddr)
	if err != nil {
		return "", fmt.Errorf("config: derive proxy.addr from server.addr %q: %w", serverAddr, err)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n >= 65535 {
		return "", fmt.Errorf("config: derive proxy.addr from server.addr %q: set proxy.addr", serverAddr)
	}
	return net.JoinHostPort(host, strconv.Itoa(n+1)), nil
}
