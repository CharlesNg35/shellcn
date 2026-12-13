package plugin

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
)

func TestLoginErrorSeparatesTransportFromCredentials(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"ssh to a non-ssh port", fmt.Errorf("ssh: handshake failed: %w", io.EOF), ErrUnavailable},
		{"ssh wrong password", errors.New("ssh: handshake failed: ssh: unable to authenticate, attempted methods [none password]"), ErrUnauthorized},
		{"webdav closed port (flattened)", errors.New(`Connect "http://127.0.0.1:1/dav/": dial tcp 127.0.0.1:1: connect: connection refused`), ErrUnavailable},
		{"webdav 401", errors.New("Connect http://h/dav/: 401 Unauthorized"), ErrUnauthorized},
		{"smb typed refused", refused, ErrUnavailable},
		{"smb logon failure", errors.New("response error: STATUS_LOGON_FAILURE"), ErrUnauthorized},
		{"ftp bad login", errors.New("530 Login incorrect."), ErrUnauthorized},
		{"ftp server hung up", io.ErrUnexpectedEOF, ErrUnavailable},
		{"ldap bind 49", errors.New(`LDAP Result Code 49 "Invalid Credentials"`), ErrUnauthorized},
		{"ldap network", errors.New(`LDAP Result Code 200 "Network Error": read tcp 127.0.0.1:1: i/o timeout`), ErrUnavailable},
		{"tls to plain port", errors.New("tls: first record does not look like a TLS handshake"), ErrUnavailable},
		{"untrusted identity", &UntrustedError{Challenge: TrustChallenge{Kind: "certificate", Value: "AB"}}, ErrUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := LoginError("login", tc.err)
			if !errors.Is(got, tc.want) {
				t.Fatalf("LoginError(%v) = %v, want it to wrap %v", tc.err, got, tc.want)
			}
			if !errors.Is(got, tc.err) {
				t.Fatalf("LoginError(%v) dropped the cause", tc.err)
			}
		})
	}
	if LoginError("login", nil) != nil {
		t.Fatal("LoginError(nil) must be nil")
	}
	var untrusted *UntrustedError
	if !errors.As(LoginError("login", &UntrustedError{}), &untrusted) {
		t.Fatal("the trust challenge must stay reachable")
	}
}
