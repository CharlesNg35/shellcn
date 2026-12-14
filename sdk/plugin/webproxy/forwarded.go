package webproxy

import (
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
)

// BrokerPeer is the RemoteAddr of a request the gateway relays to a plugin
// over its broker conn, which nothing but the gateway can reach.
const BrokerPeer = "broker"

// Only this host is a proxy by default: trusting private networks would let
// any LAN or container-bridge client write the address it is logged and rate
// limited under. Deployments behind a proxy elsewhere list it explicitly.
var defaultTrustedProxies = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
}

var trustedProxies atomic.Pointer[[]netip.Prefix]

// ClientIPHeader names the one header ClientIP reads the proxy chain from.
type ClientIPHeader string

const (
	HeaderXForwardedFor ClientIPHeader = "x-forwarded-for"
	HeaderForwarded     ClientIPHeader = "forwarded"
	HeaderXRealIP       ClientIPHeader = "x-real-ip"
)

var clientIPHeader atomic.Value

// SetClientIPHeader picks the header the front proxy writes the client
// address to; "" restores X-Forwarded-For. Only that header is read: another
// one may come from the client untouched, because a proxy only rewrites the
// header it is configured for. The gateway calls it once at startup.
func SetClientIPHeader(h ClientIPHeader) {
	if h == "" {
		h = HeaderXForwardedFor
	}
	clientIPHeader.Store(h)
}

func currentClientIPHeader() ClientIPHeader {
	if h, ok := clientIPHeader.Load().(ClientIPHeader); ok {
		return h
	}
	return HeaderXForwardedFor
}

// DefaultTrustedProxies are the networks believed when none are configured:
// loopback only.
func DefaultTrustedProxies() []netip.Prefix {
	return slices.Clone(defaultTrustedProxies)
}

// SetTrustedProxies replaces the networks whose forwarded headers are
// believed; nil restores DefaultTrustedProxies. The gateway calls it once at
// startup from its configuration.
func SetTrustedProxies(prefixes []netip.Prefix) {
	if prefixes == nil {
		trustedProxies.Store(nil)
		return
	}
	p := slices.Clone(prefixes)
	trustedProxies.Store(&p)
}

// TrustedPeer reports whether r came from a peer whose Forwarded and
// X-Forwarded-* headers can be believed: the gateway's broker conn, or an
// address in the trusted proxy networks. Anyone else could have written those
// headers themselves.
func TrustedPeer(r *http.Request) bool {
	if r.RemoteAddr == BrokerPeer {
		return true
	}
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	return trustedAddr(addr)
}

func trustedAddr(addr netip.Addr) bool {
	addr = addr.WithZone("").Unmap()
	prefixes := defaultTrustedProxies
	if p := trustedProxies.Load(); p != nil {
		prefixes = *p
	}
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ClientIP is the browser's address, with IPv4-mapped IPv6 addresses given as
// IPv4. From an untrusted peer it is the peer itself and forwarding headers
// are ignored. From a trusted proxy it reads the configured header (see
// SetClientIPHeader) and walks its chain from the right, skipping trusted
// proxies, and takes the first untrusted hop: proxies append, so everything
// left of that hop may have been written by the client. A chain of only
// trusted hops yields the deepest one, the LAN client behind them.
func ClientIP(r *http.Request) string {
	peer := r.RemoteAddr
	if h, _, err := net.SplitHostPort(peer); err == nil {
		peer = h
	}
	if TrustedPeer(r) {
		if ip := forwardedClient(forwardedChain(r)); ip != "" {
			return ip
		}
	}
	addr, err := netip.ParseAddr(strings.Trim(peer, "[]"))
	if err != nil {
		return ""
	}
	return addr.WithZone("").Unmap().String()
}

// ClientProto is the scheme the browser used, taking forwarded values only from
// a trusted peer.
func ClientProto(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	if TrustedPeer(r) {
		proto := forwardedParam(r.Header.Get("Forwarded"), "proto")
		if proto == "" {
			proto = firstListValue(r.Header.Get("X-Forwarded-Proto"))
		}
		if p := strings.ToLower(proto); p == "https" || p == "http" {
			return p
		}
	}
	return "http"
}

// ClientHost is the host the browser asked for, taking forwarded values only
// from a trusted peer.
func ClientHost(r *http.Request) string {
	if TrustedPeer(r) {
		if host := forwardedParam(r.Header.Get("Forwarded"), "host"); host != "" {
			return host
		}
		if host := firstListValue(r.Header.Get("X-Forwarded-Host")); host != "" {
			return host
		}
	}
	return r.Host
}

func firstListValue(v string) string {
	v, _, _ = strings.Cut(v, ",")
	return strings.Trim(strings.TrimSpace(v), `"`)
}

func forwardedParam(header, key string) string {
	first, _, _ := strings.Cut(header, ",")
	for _, pair := range strings.Split(first, ";") {
		name, value, ok := strings.Cut(pair, "=")
		if ok && strings.EqualFold(strings.TrimSpace(name), key) {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}

func parseForwardedIP(v string) string {
	v = strings.Trim(strings.TrimSpace(v), `"`)
	if strings.HasPrefix(v, "[") {
		if end := strings.IndexByte(v, ']'); end > 0 {
			v = v[1:end]
		}
	} else if h, _, err := net.SplitHostPort(v); err == nil {
		v = h
	}
	addr, err := netip.ParseAddr(v)
	if err != nil {
		return ""
	}
	return addr.WithZone("").Unmap().String()
}

// forwardedChain lists the forwarded client hops, oldest first, from the
// configured header only.
func forwardedChain(r *http.Request) []string {
	switch currentClientIPHeader() {
	case HeaderForwarded:
		var hops []string
		for _, element := range splitList(strings.Join(r.Header.Values("Forwarded"), ",")) {
			hops = append(hops, forwardedParam(element, "for"))
		}
		return hops
	case HeaderXRealIP:
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return []string{xri}
		}
		return nil
	default:
		return splitList(strings.Join(r.Header.Values("X-Forwarded-For"), ","))
	}
}

func forwardedClient(hops []string) string {
	deepest := ""
	for i := len(hops) - 1; i >= 0; i-- {
		ip := parseForwardedIP(hops[i])
		if ip == "" {
			// An unparseable hop (obfuscated "unknown", garbage) ends what
			// the trusted chain vouches for.
			return deepest
		}
		addr, _ := netip.ParseAddr(ip)
		if !trustedAddr(addr) {
			return ip
		}
		deepest = ip
	}
	return deepest
}

func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
