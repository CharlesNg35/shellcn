package proxmox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const ticketPath = "/nodes/pve/qemu/100/vncwebsocket?port=5900&vncticket=PVEVNC%3ASECRETTICKET"

func consoleSession(addr string) *Session {
	return &Session{
		httpc:  &http.Client{},
		wsBase: "wss://user:pass@" + addr + "/api2/json",
		apply:  func(http.Header) {},
	}
}

// A failed console dial quotes the URL it dialled; the one-shot ticket in its
// query must not reach the client, the log or the audit, whichever way it fails.
func TestConsoleDialErrorsNeverCarryTheTicket(t *testing.T) {
	refused := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		_ = ln.Close()
		return addr
	}()
	untrusted := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(untrusted.Close)
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = silent.Close() })
	go func() {
		for {
			conn, err := silent.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()

	for _, tc := range []struct {
		name, addr string
		timeout    bool
	}{
		{"refused", refused, false},
		{"untrusted certificate", strings.TrimPrefix(untrusted.URL, "https://"), false},
		{"timeout", silent.Addr().String(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Only the silent server may hit the deadline; the others fail on
			// their own, and a TLS handshake under -race on a busy runner can
			// outlast a short one.
			wait := 30 * time.Second
			if tc.timeout {
				wait = 300 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			defer cancel()
			_, err := consoleSession(tc.addr).dialWS(ctx, ticketPath)
			if err == nil {
				t.Fatal("dial succeeded")
			}
			for _, text := range []string{err.Error(), plugin.UserMessage(err), fmt.Sprint(err)} {
				for _, secret := range []string{"vncticket", "SECRETTICKET", "user:pass"} {
					if strings.Contains(text, secret) {
						t.Fatalf("%q leaked into %q", secret, text)
					}
				}
			}
			if !errors.Is(err, plugin.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) != tc.timeout {
				t.Fatalf("chain lost: %v", err)
			}
		})
	}
}

// A failed re-login is the upstream credential, not the person's session: the
// API answers 503, never 401.
func TestUpstreamLoginFailureIsUnavailable(t *testing.T) {
	err := mapErr(fmt.Errorf("%w: proxmox login failed", plugin.ErrUnauthorized))
	if status, _ := plugin.HTTPStatusFor(err); status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", status)
	}
}
