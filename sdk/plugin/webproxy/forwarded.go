package webproxy

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// BrokerPeer is the RemoteAddr of a request the gateway relays to a plugin
// over its broker conn, which nothing but the gateway can reach.
const BrokerPeer = "broker"

// TrustedPeer reports whether r came from a peer whose Forwarded and
// X-Forwarded-* headers can be believed: the gateway's broker conn, or a
// loopback, private or link-local address. Anyone else could have written those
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
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast()
}

// ClientIP is the browser's address: the forwarded one when the peer is
// trusted, otherwise the peer itself.
func ClientIP(r *http.Request) string {
	peer := r.RemoteAddr
	if h, _, err := net.SplitHostPort(peer); err == nil {
		peer = h
	}
	if TrustedPeer(r) {
		for _, v := range []string{
			forwardedParam(r.Header.Get("Forwarded"), "for"),
			firstListValue(r.Header.Get("X-Forwarded-For")),
			firstListValue(r.Header.Get("X-Real-IP")),
		} {
			if ip := parseForwardedIP(v); ip != "" {
				return ip
			}
		}
	}
	if _, err := netip.ParseAddr(strings.Trim(peer, "[]")); err != nil {
		return ""
	}
	return strings.Trim(peer, "[]")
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
	return addr.String()
}
