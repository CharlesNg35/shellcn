package config

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

// trustNoProxy is the trusted_proxies entry that believes no forwarded headers.
const trustNoProxy = "none"

// ParsedTrustedProxies parses server.trusted_proxies. Bare addresses are single
// hosts. Nil means none are configured, so the defaults apply; ["none"] gives
// an empty, non-nil list that trusts no proxy.
func (c ServerConfig) ParsedTrustedProxies() ([]netip.Prefix, error) {
	var out []netip.Prefix
	none := false
	for _, raw := range c.TrustedProxies {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if strings.EqualFold(raw, trustNoProxy) {
			none = true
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
	if none {
		if len(out) > 0 {
			return nil, fmt.Errorf("server.trusted_proxies: %q cannot be combined with addresses", trustNoProxy)
		}
		return []netip.Prefix{}, nil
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

// checkPublicURLApart refuses a public URL that the proxy origin would also
// serve: the app trusts its public origin, so a proxied app there would pass
// the app's cross-origin and WebSocket origin checks.
func (c Config) checkPublicURLApart() error {
	public, err := c.Server.ParsedPublicURL()
	if err != nil || public == nil {
		return err
	}
	proxy, err := c.Proxy.ParsedOrigin()
	if err != nil {
		return err
	}
	pubHost, pubPort := hostPort(public.Scheme, public.Host)
	if proxy == nil {
		listen, err := c.Proxy.ListenAddr(c.Server.Addr)
		if err != nil {
			return err
		}
		if _, port, err := net.SplitHostPort(listen); err == nil && port == pubPort {
			return fmt.Errorf("config: server.public_url %q uses port %s, where proxied apps are served; set proxy.origin or move proxy.addr", c.Server.PublicURL, port)
		}
		return nil
	}
	proxyHost, proxyPort := hostPort(proxy.Scheme, proxy.Host)
	under := proxy.Wildcard && strings.HasSuffix(pubHost, "."+proxyHost)
	if pubPort == proxyPort && (pubHost == proxyHost && !proxy.Wildcard || under) {
		return fmt.Errorf("config: server.public_url %q is inside proxy.origin %q; proxied apps must be on another origin", c.Server.PublicURL, c.Proxy.Origin)
	}
	return nil
}

func hostPort(scheme, hostport string) (string, string) {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
		port = "80"
		if scheme == "https" {
			port = "443"
		}
	}
	return strings.ToLower(strings.Trim(host, "[]")), port
}
