package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

// ParsedTrustedProxies parses server.trusted_proxies. Bare addresses are single
// hosts. Nil means none are configured, so the defaults apply.
func (c ServerConfig) ParsedTrustedProxies() ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, raw := range c.TrustedProxies {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(raw); err == nil {
			out = append(out, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			return nil, fmt.Errorf("server.trusted_proxies: %q is not an address or CIDR", raw)
		}
		addr = addr.Unmap()
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}

// ParsedPublicURL parses server.public_url; nil means links follow the request.
func (c ServerConfig) ParsedPublicURL() (*url.URL, error) {
	if strings.TrimSpace(c.PublicURL) == "" {
		return nil, nil
	}
	u, err := url.Parse(strings.TrimSpace(c.PublicURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("server.public_url %q: want http(s)://host[:port]", c.PublicURL)
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, fmt.Errorf("server.public_url %q: only a scheme and host are allowed", c.PublicURL)
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}
