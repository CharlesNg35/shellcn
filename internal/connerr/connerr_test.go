package connerr

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestClassifyText(t *testing.T) {
	cases := []struct {
		name string
		msg  string
		want Cause
	}{
		{"pg refused", `unavailable: PostgreSQL ping "x": failed to connect to user=u database=x: 127.0.0.1:1 (127.0.0.1): dial error: dial tcp 127.0.0.1:1: connect: connection refused`, Refused},
		{"pg auth", `failed to connect to user=app database=shop: 10.0.0.5:5432 (10.0.0.5): server error: FATAL: password authentication failed for user "app" (SQLSTATE 28P01)`, Auth},
		{"pg tls", `failed to connect to user=u database=d: 10.0.0.5:5432 (10.0.0.5): tls error: tls: failed to verify certificate: x509: certificate signed by unknown authority`, TLS},
		{"mysql refused", `dial tcp 127.0.0.1:3306: connect: connection refused`, Refused},
		{"mongo selection timeout", `server selection error: context deadline exceeded, current topology: { Type: Unknown, Servers: [{ Addr: db:27017, Type: Unknown }, ] }`, Timeout},
		{"ssh handshake eof", `ssh: handshake failed: EOF`, Protocol},
		{"ssh to a non-ssh port wrapped as unauthorized", `unauthorized: ssh handshake failed: ssh: handshake failed: EOF`, Protocol},
		{"webdav closed port wrapped as unauthorized", `unauthorized: webdav connect failed: Connect "http://127.0.0.1:1/dav/": dial tcp 127.0.0.1:1: connect: connection refused`, Refused},
		{"ftp bad login", `unauthorized: ftp login failed: 530 Login incorrect.`, Auth},
		{"rdp untrusted", `unauthorized: server certificate AB:CD is not trusted yet; verify it and trust it to connect`, Untrusted},
		{"rdp rejected", `unauthorized: the RDP server rejected the username or password`, Auth},
		{"bare unauthorized", `unauthorized: proxmox login failed`, Auth},
		{"dns", `dial tcp: lookup db.invalid on 127.0.0.53:53: no such host`, DNS},
		{"io timeout", `dial tcp 10.255.255.1:22: i/o timeout`, Timeout},
		{"no route", `dial tcp 10.0.0.9:22: connect: no route to host`, Unreachable},
		{"net unreachable", `dial tcp [2001:db8::1]:22: connect: network is unreachable`, Unreachable},
		{"tls to a plain port", `error during connect: Get "https://10.0.0.2:2376/v1.45/info": tls: first record does not look like a TLS handshake`, Protocol},
		{"k8s unauthorized", `the server has asked for the client to provide credentials (Unauthorized)`, Auth},
		{"empty", "", Unknown},
		{"other", "something odd happened", Unknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyText(tc.msg); got != tc.want {
				t.Fatalf("ClassifyText(%q) = %q, want %q", tc.msg, got, tc.want)
			}
		})
	}
}

func TestClassifyTyped(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want Cause
	}{
		{"nil", nil, Unknown},
		{"refused", &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, Refused},
		{"dns", fmt.Errorf("ping: %w", &net.DNSError{Err: "no such host", Name: "x.invalid", IsNotFound: true}), DNS},
		{"dns timeout", &net.DNSError{Err: "i/o timeout", Name: "x", IsTimeout: true}, Timeout},
		{"deadline", fmt.Errorf("open: %w", context.DeadlineExceeded), Timeout},
		{"os deadline", os.ErrDeadlineExceeded, Timeout},
		{"unreachable", os.NewSyscallError("connect", syscall.EHOSTUNREACH), Unreachable},
		{"x509", fmt.Errorf("handshake: %w", x509.UnknownAuthorityError{}), TLS},
		{"text fallback", errors.New("pq: password authentication failed for user"), Auth},
		{"changed identity behind an unauthorized wrap", fmt.Errorf("%w: ssh: %w", plugin.ErrUnauthorized, &plugin.UntrustedError{Challenge: plugin.TrustChallenge{Kind: "host key", Value: "SHA256:new", Expected: "SHA256:old", Mismatch: true}}), Untrusted},
		{"untrusted identity", fmt.Errorf("rdp: %w", &plugin.UntrustedError{Challenge: plugin.TrustChallenge{Kind: "certificate", Value: "AB"}}), Untrusted},
		{"login over a refused dial", plugin.LoginError("webdav connect failed", &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}), Refused},
		{"login over a hang-up", plugin.LoginError("ssh handshake failed", fmt.Errorf("ssh: handshake failed: %w", io.EOF)), Protocol},
		{"real login failure", plugin.LoginError("smb login failed", errors.New("response error: STATUS_LOGON_FAILURE")), Auth},
		{"a plugin's explicit rejection beats a handshake in the text", fmt.Errorf("%w: ssh handshake failed: %w", plugin.ErrUnauthorized, errors.New("ssh: handshake failed: ssh: unable to authenticate")), Auth},
		{"protocol words in an unavailable error stay transport", fmt.Errorf("%w: ping: %w", plugin.ErrUnavailable, errors.New("connection() error occurred during connection handshake")), Unreachable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Classify(tc.err); got != tc.want {
				t.Fatalf("Classify(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

func TestMessage(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"sentinel prefixes", fmt.Errorf("%w: %w", plugin.ErrUnavailable, fmt.Errorf("%w: PostgreSQL ping failed", plugin.ErrUnavailable)), "PostgreSQL ping failed"},
		{"a prefix word inside the text stays", errors.New("host unavailable: down"), "host unavailable: down"},
		{"resolver", fmt.Errorf("%w: dial tcp: lookup db.invalid on 185.12.64.2:53: no such host", plugin.ErrUnavailable), "dial tcp: lookup db.invalid: no such host"},
		{"url credentials", errors.New(`Get "https://admin:s3cret@10.0.0.2/api": dial tcp: connection refused`), `Get "https://xxxxx@10.0.0.2/api": dial tcp: connection refused`},
		{"encoded url credentials in a dsn", errors.New(`cannot parse postgres://u:xxxxx@[http:%2F%2Fu:URLSECRET%40127.0.0.1]:5432/db`), `cannot parse postgres://xxxxx@[http:%2F%2Fxxxxx%40127.0.0.1]:5432/db`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Message(tc.err); got != tc.want {
				t.Errorf("Message() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSSLModeIsNotATLSFailure(t *testing.T) {
	msg := `cannot parse "host=x sslmode=bogus": invalid sslmode`
	if got := ClassifyText(msg); got == TLS {
		t.Fatalf("ClassifyText(%q) = TLS, want a non-TLS cause", msg)
	}
}
