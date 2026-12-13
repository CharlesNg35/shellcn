package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"

	"github.com/charlesng35/shellcn/internal/weborigin"
	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
	"golang.org/x/net/idna"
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

// ParsedClientIPHeader validates server.client_ip_header; empty means
// X-Forwarded-For.
func (c ServerConfig) ParsedClientIPHeader() (webproxy.ClientIPHeader, error) {
	switch h := webproxy.ClientIPHeader(strings.ToLower(strings.TrimSpace(c.ClientIPHeader))); h {
	case "":
		return webproxy.HeaderXForwardedFor, nil
	case webproxy.HeaderXForwardedFor, webproxy.HeaderForwarded, webproxy.HeaderXRealIP:
		return h, nil
	default:
		return "", fmt.Errorf("server.client_ip_header %q: want x-forwarded-for, forwarded or x-real-ip", c.ClientIPHeader)
	}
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
	host, err := asciiHost(u.Hostname())
	if err != nil {
		return nil, fmt.Errorf("server.public_url %q: %w", c.PublicURL, err)
	}
	if port := u.Port(); port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	// Browsers send Origin in lower case and with an IDN host in punycode, and
	// exact-origin checks compare it as is.
	return &url.URL{Scheme: strings.ToLower(u.Scheme), Host: host}, nil
}

// asciiHost is a host as a browser puts it in an Origin header: an IP as is,
// a domain lower case and in punycode. A trailing dot names a different
// origin than the host without it, so it is refused rather than guessed.
func asciiHost(host string) (string, error) {
	if net.ParseIP(host) != nil {
		return strings.ToLower(host), nil
	}
	if strings.HasSuffix(host, ".") {
		return "", errors.New("remove the trailing dot from the host")
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return "", fmt.Errorf("host is not a valid domain name: %w", err)
	}
	return ascii, nil
}

// checkPublicURLApart refuses a public URL whose origin the proxy origin would
// also serve: the app trusts its public origin for writes and WebSockets, so a
// proxied app there would pass those checks. Origins compare as browsers draw
// them (scheme, host, effective port), the same way the trust is applied.
func (c Config) checkPublicURLApart() error {
	public, err := c.Server.ParsedPublicURL()
	if err != nil || public == nil {
		return err
	}
	proxy, err := c.Proxy.ParsedOrigin()
	if err != nil {
		return err
	}
	pub, ok := weborigin.From(public.Scheme, public.Host)
	if !ok {
		return fmt.Errorf("config: server.public_url %q is not an http(s) origin", c.Server.PublicURL)
	}
	if proxy == nil {
		// Proxied apps are then served on the proxy listener's port of the
		// host the browser used, with the app's scheme.
		listen, err := c.Proxy.ListenAddr(c.Server.Addr)
		if err != nil {
			return err
		}
		if _, port, err := net.SplitHostPort(listen); err == nil && port == pub.Port {
			return fmt.Errorf("config: server.public_url %q uses port %s, where proxied apps are served; set proxy.origin or move proxy.addr", c.Server.PublicURL, port)
		}
		return nil
	}
	served, ok := weborigin.From(proxy.Scheme, proxy.Host)
	if !ok {
		return fmt.Errorf("config: proxy.origin %q is not an http(s) origin", c.Proxy.Origin)
	}
	if (!proxy.Wildcard && pub == served) || (proxy.Wildcard && pub.Under(served)) {
		return fmt.Errorf("config: server.public_url %q is inside proxy.origin %q; proxied apps must be on another origin", c.Server.PublicURL, c.Proxy.Origin)
	}
	return nil
}
