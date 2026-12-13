package plugin

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"syscall"
)

// LoginError wraps a failure from a step that both reaches the server and
// authenticates. Only a failure that is not a transport problem is reported as
// ErrUnauthorized: a closed port, a timeout, a server that hangs up or speaks
// another protocol, or a TLS failure is ErrUnavailable, so the user is not told
// to fix a password when the address is wrong. The cause stays wrapped.
func LoginError(what string, err error) error {
	if err == nil {
		return nil
	}
	if IsTransportError(err) {
		return fmt.Errorf("%w: %s: %w", ErrUnavailable, what, err)
	}
	return fmt.Errorf("%w: %s: %w", ErrUnauthorized, what, err)
}

var transportText = regexp.MustCompile(`connection refused|connection reset|broken pipe|no such host|` +
	`i/o timeout|timed out|deadline exceeded|network is unreachable|no route to host|` +
	`\beof\b|x509|tls:|first record does not look like`)

// IsTransportError reports whether err comes from reaching or talking to the
// server rather than from the server refusing the credentials. Drivers that
// flatten errors to text are matched on their message.
func IsTransportError(err error) bool {
	var (
		netErr     net.Error
		opErr      *net.OpError
		dnsErr     *net.DNSError
		unknownCA  x509.UnknownAuthorityError
		hostname   x509.HostnameError
		invalid    x509.CertificateInvalidError
		record     tls.RecordHeaderError
		verifyErr  *tls.CertificateVerificationError
		untrusted  *UntrustedError
		errnoValue syscall.Errno
	)
	if errors.As(err, &untrusted) {
		return false
	}
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF),
		errors.As(err, &opErr), errors.As(err, &dnsErr), errors.As(err, &netErr),
		errors.As(err, &unknownCA), errors.As(err, &hostname), errors.As(err, &invalid),
		errors.As(err, &record), errors.As(err, &verifyErr), errors.As(err, &errnoValue):
		return true
	}
	return transportText.MatchString(strings.ToLower(err.Error()))
}
