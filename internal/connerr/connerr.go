// Package connerr classifies connection failures into a small set of causes the
// UI can explain. It knows no protocol: plugins mark a rejected login with
// plugin.ErrUnauthorized, and everything else is read from Go's own network,
// TLS and context errors.
package connerr

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"regexp"
	"strings"
	"syscall"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Cause is a protocol-agnostic reason a connection could not be established.
type Cause string

const (
	Unknown     Cause = ""
	Refused     Cause = "refused"
	Timeout     Cause = "timeout"
	DNS         Cause = "dns"
	Auth        Cause = "auth"
	TLS         Cause = "tls"
	Unreachable Cause = "unreachable"
	// Protocol means the server answered, but not in the expected protocol:
	// usually the wrong port.
	Protocol Cause = "protocol"
	// Untrusted means the server identity is not pinned yet. The client answers
	// it with the trust prompt rather than as a failure.
	Untrusted Cause = "untrusted"
	// IdentityChanged is recorded as a connection's health when the server
	// presented an identity other than the pinned one. The connect answer
	// stays Untrusted, so the client still offers the trust prompt.
	IdentityChanged Cause = "identity_changed"
)

// Classify inspects typed errors first: the transport, then a plugin's explicit
// credential rejection. It falls back to the message text, since some drivers
// flatten the underlying network error into a string.
func Classify(err error) Cause {
	if err == nil {
		return Unknown
	}
	if c := classifyTyped(err); c != Unknown {
		return c
	}
	if errors.Is(err, plugin.ErrUnauthorized) {
		return Auth
	}
	return ClassifyText(err.Error())
}

func classifyTyped(err error) Cause {
	var untrusted *plugin.UntrustedError
	if errors.As(err, &untrusted) {
		return Untrusted
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		if dnsErr.IsTimeout {
			return Timeout
		}
		return DNS
	}
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return Refused
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return Unreachable
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return Timeout
	}
	if isTLSError(err) {
		return TLS
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return Timeout
	}
	return Unknown
}

func isTLSError(err error) bool {
	var (
		unknownAuthority x509.UnknownAuthorityError
		hostname         x509.HostnameError
		invalid          x509.CertificateInvalidError
		record           tls.RecordHeaderError
		verify           *tls.CertificateVerificationError
	)
	return errors.As(err, &unknownAuthority) || errors.As(err, &hostname) ||
		errors.As(err, &invalid) || errors.As(err, &record) || errors.As(err, &verify)
}

type textRule struct {
	cause    Cause
	patterns []string
}

// Ordered from the most specific evidence to the least. Only Go's standard
// network and TLS wording and plain-language credential phrases appear here,
// never a protocol's own vocabulary: plugins report rejected logins as
// plugin.ErrUnauthorized instead.
var textRules = []textRule{
	{Untrusted, []string{"is not trusted yet", "does not match the pinned value"}},
	{DNS, []string{"no such host", "name resolution", "server misbehaving"}},
	{Refused, []string{"connection refused", "actively refused", "econnrefused"}},
	{Unreachable, []string{"no route to host", "network is unreachable", "host is unreachable", "ehostunreach", "enetunreach"}},
	{Timeout, []string{"i/o timeout", "deadline exceeded", "timed out", "timeout"}},
	{Protocol, []string{
		"first record does not look like a tls handshake", "handshake failed: eof",
		"unexpected eof", "malformed", "protocol error", "bad packet",
	}},
	{TLS, []string{"x509", "certificate", "tls: ", "tls handshake"}},
	{Unreachable, []string{"handshake", "connection reset", "broken pipe", "eof"}},
	{Auth, []string{
		"authentication failed", "unable to authenticate", "authentication required",
		"invalid credentials", "username or password", "login incorrect",
		"login failed", "permission denied", "unauthorized", "status code 401", "auth error",
	}},
}

// ClassifyText matches common driver messages. It is the only option once a
// failure has been reduced to a string, such as a stored session reason.
func ClassifyText(msg string) Cause {
	lower := strings.ToLower(msg)
	if lower == "" {
		return Unknown
	}
	for _, rule := range textRules {
		for _, p := range rule.patterns {
			if strings.Contains(lower, p) {
				return rule.cause
			}
		}
	}
	return Unknown
}

var (
	// "lookup db on 10.0.0.2:53: no such host" names the gateway's resolver,
	// which is none of the caller's business.
	resolverAddr = regexp.MustCompile(`(lookup \S+) on \S+?:\d+:`)
	// Credentials typed into a URL, plain ("http://u:p@h") or percent-encoded
	// inside another driver's DSN ("http:%2F%2Fu:p%40h").
	urlUserinfo        = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s@]+@`)
	encodedURLUserinfo = regexp.MustCompile(`(?i)(%2F%2F)[^/\s@]*?%40`)
)

// Message is a connection failure's text for people and for the audit log:
// plugin.UserMessage without the sentinel prefixes, with any URL credentials
// and the gateway's own resolver address removed.
func Message(err error) string {
	if err == nil {
		return ""
	}
	return Scrub(plugin.UserMessage(err))
}

// Scrub removes URL credentials and the gateway's resolver address from text
// that may be shown or stored, such as a target address or a driver error.
func Scrub(text string) string {
	text = urlUserinfo.ReplaceAllString(text, "${1}xxxxx@")
	text = encodedURLUserinfo.ReplaceAllString(text, "${1}xxxxx%40")
	return resolverAddr.ReplaceAllString(text, "$1:")
}
