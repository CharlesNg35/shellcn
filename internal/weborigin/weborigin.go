// Package weborigin compares browser origins the way browsers draw them:
// scheme, host and effective port, with the host case-insensitive.
package weborigin

import (
	"net"
	"net/url"
	"strings"
)

// Origin is a normalised http(s) origin.
type Origin struct {
	Scheme string
	Host   string // lower case, no trailing dot, IPv6 without brackets
	Port   string // always explicit
}

// String renders the origin as scheme://host:port.
func (o Origin) String() string {
	return o.Scheme + "://" + net.JoinHostPort(o.Host, o.Port)
}

// Serialized renders the origin the way browsers send it in an Origin header:
// the scheme's default port is left out.
func (o Origin) Serialized() string {
	if (o.Scheme == "https" && o.Port == "443") || (o.Scheme == "http" && o.Port == "80") {
		host := o.Host
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		return o.Scheme + "://" + host
	}
	return o.String()
}

// From normalises a scheme and a host[:port]; ok is false unless the scheme
// is http or https and the host is non-empty.
func From(scheme, hostport string) (Origin, bool) {
	scheme = strings.ToLower(scheme)
	if scheme != "http" && scheme != "https" {
		return Origin{}, false
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = hostport, ""
	}
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if host == "" {
		return Origin{}, false
	}
	if port == "" {
		port = "80"
		if scheme == "https" {
			port = "443"
		}
	}
	return Origin{Scheme: scheme, Host: host, Port: port}, true
}

// Parse normalises an Origin header or a bare origin URL.
func Parse(raw string) (Origin, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Origin{}, false
	}
	return From(u.Scheme, u.Host)
}

// Under reports whether o is a subdomain of parent with the same scheme and
// port, as an origin served by a "*."+parent wildcard is.
func (o Origin) Under(parent Origin) bool {
	return o.Scheme == parent.Scheme && o.Port == parent.Port && strings.HasSuffix(o.Host, "."+parent.Host)
}
