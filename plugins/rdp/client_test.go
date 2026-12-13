package rdp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/x90skysn3k/grdp/core"
)

// fakeRDPServer accepts connections and hands each to serve.
func fakeRDPServer(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return ln.Addr().String()
}

// testOptions gives the login a timeout no loaded CI runner reaches, so a test
// that expects another failure never sees the timeout win the race instead.
// Tests of the timeout itself set a short one.
func testOptions(addr string) rdpOptions {
	return rdpOptions{addr: addr, user: "u", password: "p", width: 800, height: 600, tls: tlsPolicy{mode: tlsModeInsecure}, timeout: time.Minute}
}

func TestDialRDPFailsWhenServerDropsLogin(t *testing.T) {
	addr := fakeRDPServer(t, func(c net.Conn) {
		_, _ = c.Read(make([]byte, 512)) // X.224 connection request
		_ = c.Close()
	})
	c, err := dialRDP(context.Background(), testOptions(addr), rdpHandlers{})
	if err == nil {
		c.Close()
		t.Fatal("dialRDP reported success although the server never activated the session")
	}
}

func TestDialRDPTimesOutAndClosesSocket(t *testing.T) {
	closed := make(chan struct{})
	addr := fakeRDPServer(t, func(c net.Conn) {
		_, _ = c.Read(make([]byte, 512))
		_, _ = io.Copy(io.Discard, c) // returns once the client closes
		close(closed)
	})
	opts := testOptions(addr)
	opts.timeout = 500 * time.Millisecond
	start := time.Now()
	_, err := dialRDP(context.Background(), opts, rdpHandlers{})
	if !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("error = %v, want a timeout mapped to ErrUnavailable", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("dialRDP took %s, want it bounded by the login timeout", elapsed)
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("the client socket stayed open after the failed login")
	}
}

func TestDialRDPRefusesLegacySecurityWhenVerifying(t *testing.T) {
	addr := fakeRDPServer(t, func(c net.Conn) {
		_, _ = c.Read(make([]byte, 512))
		// X.224 connection confirm without a negotiation response: the server
		// only speaks standard RDP security, which cannot be verified.
		_, _ = c.Write([]byte{3, 0, 0, 11, 6, 0xd0, 0, 0, 0x12, 0x34, 0})
		_, _ = io.Copy(io.Discard, c)
	})
	opts := testOptions(addr)
	opts.tls = tlsPolicy{mode: tlsModePinned}
	_, err := dialRDP(context.Background(), opts, rdpHandlers{})
	if err == nil || !strings.Contains(err.Error(), "does not support TLS") {
		t.Fatalf("error = %v, want a refusal of legacy RDP security", err)
	}
}

// A server that hangs up at once must fail the login at once: grdp reads the
// socket before its layers subscribe, so without the read gate the hang-up
// could go unheard until the login timeout.
func TestDialRDPFailsFastWhenServerHangsUpImmediately(t *testing.T) {
	addr := fakeRDPServer(t, func(c net.Conn) { _ = c.Close() })
	for range 50 {
		done := make(chan error, 1)
		go func() {
			c, err := dialRDP(context.Background(), testOptions(addr), rdpHandlers{})
			if err == nil {
				c.Close()
			}
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("dialRDP succeeded against a server that hung up")
			}
		case <-time.After(20 * time.Second):
			t.Fatal("dialRDP waited for the login timeout instead of seeing the hang-up")
		}
	}
}

// Concurrent sessions must not race on grdp's package-global logger.
func TestConcurrentDialsDoNotRace(t *testing.T) {
	addr := fakeRDPServer(t, func(c net.Conn) { _ = c.Close() })
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if c, err := dialRDP(context.Background(), testOptions(addr), rdpHandlers{}); err == nil {
				c.Close()
			}
		})
	}
	wg.Wait()
}

// A login that times out while the TLS handshake is stalled must close the
// socket without touching the TLS state grdp's read loop is still building.
func TestDialRDPTimeoutDuringStalledTLSHandshake(t *testing.T) {
	addr := fakeRDPServer(t, func(c net.Conn) {
		_, _ = c.Read(make([]byte, 512))
		// X.224 connection confirm selecting TLS, then silence: the client's
		// ClientHello is never answered.
		_, _ = c.Write([]byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0x12, 0x34, 0, 2, 0, 8, 0, 1, 0, 0, 0})
		_, _ = io.Copy(io.Discard, c)
	})
	for range 5 {
		opts := testOptions(addr)
		opts.timeout = 200 * time.Millisecond
		if _, err := dialRDP(context.Background(), opts, rdpHandlers{}); !errors.Is(err, plugin.ErrUnavailable) {
			t.Fatalf("error = %v, want a login timeout", err)
		}
	}
}

func TestClassifyClosedDuringSignIn(t *testing.T) {
	c := &rdpClient{guard: newCertGuard(nil, nil)}
	for _, tc := range []struct {
		name string
		err  *core.RDPError
		want error
	}{
		{"orderly close after the credentials", &core.RDPError{Kind: core.ErrKindNetwork, Message: nlaReplyToCredentials, Wrapped: fmt.Errorf("read DER tag: %w", io.EOF)}, plugin.ErrUnauthorized},
		{"reset after the credentials", &core.RDPError{Kind: core.ErrKindNetwork, Message: nlaReplyToCredentials, Wrapped: fmt.Errorf("read DER tag: %w", syscall.ECONNRESET)}, plugin.ErrUnavailable},
		{"truncated reply", &core.RDPError{Kind: core.ErrKindNetwork, Message: nlaReplyToCredentials, Wrapped: fmt.Errorf("read DER body: %w", io.ErrUnexpectedEOF)}, plugin.ErrUnavailable},
		{"close at an earlier step", &core.RDPError{Kind: core.ErrKindNetwork, Message: "read NLA challenge", Wrapped: io.EOF}, plugin.ErrUnavailable},
		{"credentials rejected with a CredSSP code", &core.RDPError{Kind: core.ErrKindAuth, Message: "STATUS_LOGON_FAILURE"}, plugin.ErrUnauthorized},
	} {
		if err := c.classify(tc.err); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
}
