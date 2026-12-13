// Package connerr classifies connection failures into a small set of causes the
// UI can explain, independent of which protocol driver produced them.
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
)

// Classify inspects typed errors first and falls back to the message text, since
// many drivers flatten the underlying network error into a string.
func Classify(err error) Cause {
	if err == nil {
		return Unknown
	}
	if c := classifyTyped(err); c != Unknown {
		return c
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

// Ordered from the most specific evidence to the least: a driver's explicit
// credential rejection, then transport failures. The bare "unauthorized"
// status word only counts when nothing more specific matched, because some
// drivers wrap every connect failure in it.
var textRules = []textRule{
	{Untrusted, []string{"is not trusted yet", "does not match the pinned value"}},
	{Auth, []string{
		"password authentication failed", "sqlstate 28p01", "sqlstate 28000",
		"access denied for user", "authenticationfailed", "authentication failed",
		"wrongpass", "noauth", "unable to authenticate", "invalid credentials",
		"permission denied (publickey", "invalid username or password",
		"ldap result code 49", "status code 401", "401 unauthorized",
		"status_logon_failure", "530 login", "rejected the username or password",
	}},
	{DNS, []string{"no such host", "name resolution", "server misbehaving"}},
	{Refused, []string{"connection refused", "actively refused", "econnrefused"}},
	{Unreachable, []string{"no route to host", "network is unreachable", "host is unreachable", "ehostunreach", "enetunreach"}},
	{Timeout, []string{"i/o timeout", "deadline exceeded", "timed out", "timeout"}},
	{Protocol, []string{
		"first record does not look like a tls handshake", "handshake failed: eof",
		"ssh: handshake failed", "unexpected eof", "malformed", "protocol error", "bad packet",
	}},
	{TLS, []string{"x509", "certificate", "tls: ", "tls handshake", "ssl"}},
	{Unreachable, []string{"handshake", "connection reset", "broken pipe", "eof"}},
	{Auth, []string{"unauthorized", "login failed", "auth error"}},
}

// ClassifyText matches common driver messages. It is the only option once a
// failure has been reduced to a string, such as a stored session reason.
func ClassifyText(msg string) Cause {
	lower := strings.ToLower(Clean(msg))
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
	codePrefix = regexp.MustCompile(`^(?:unavailable|invalid input|not found|forbidden|unauthorized|internal|unknown|deadline exceeded|canceled|conflict|not supported):\s*`)
	// "lookup db on 10.0.0.2:53: no such host" names the gateway's resolver,
	// which is none of the caller's business.
	resolverAddr = regexp.MustCompile(`(lookup \S+) on \S+?:\d+:`)
)

// Clean strips leading status-code prefixes ("unavailable: ") that describe how
// the server classified a failure rather than what went wrong, and hides the
// gateway's own resolver address.
func Clean(msg string) string {
	out := strings.TrimSpace(msg)
	for {
		next := codePrefix.ReplaceAllString(out, "")
		if next == out {
			return resolverAddr.ReplaceAllString(out, "$1:")
		}
		out = strings.TrimSpace(next)
	}
}
