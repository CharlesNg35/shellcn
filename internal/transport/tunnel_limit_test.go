package transport_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"

	"github.com/charlesng35/shellcn/internal/transport"
)

// gatewayTunnel serves the gateway side of a tunnel with the given read limit
// and returns the agent's websocket plus the registry it registers into.
func gatewayTunnel(t *testing.T, limit int64) (*websocket.Conn, *transport.Registry, <-chan error) {
	t.Helper()
	reg := transport.NewRegistry()
	done := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_, err = transport.ServeGatewayTunnel(r.Context(), c, "c1", reg, false, limit, nil)
		done <- err
	}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c, reg, done
}

// Tunnel traffic far larger than the limit still flows: yamux never sends a
// websocket message bigger than one stream window.
func TestTunnelCarriesBulkTrafficUnderTheReadLimit(t *testing.T) {
	c, reg, _ := gatewayTunnel(t, transport.MinTunnelMessageLimit)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess, err := yamux.Server(transport.TunnelConn(ctx, c, transport.MinTunnelMessageLimit), agentYamuxConfig())
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			st, err := sess.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(st, st); _ = st.Close() }()
		}
	}()

	var dial transport.DialFunc
	for deadline := time.Now().Add(5 * time.Second); dial == nil; {
		if d, ok := reg.Dialer("c1"); ok {
			dial = d
		} else if time.Now().After(deadline) {
			t.Fatal("tunnel never registered")
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	conn, err := dial(ctx, "tcp", "ignored")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	payload := bytes.Repeat([]byte("0123456789abcdef"), 1<<17) // 2 MiB
	go func() { _, _ = conn.Write(payload) }()
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatalf("echo through the tunnel: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("echoed payload differs")
	}
}

// One message over the limit tears the tunnel down instead of being buffered.
func TestTunnelRejectsOversizedMessage(t *testing.T) {
	c, _, done := gatewayTunnel(t, transport.MinTunnelMessageLimit)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.CloseRead(ctx)
	_ = c.Write(ctx, websocket.MessageBinary, make([]byte, transport.MinTunnelMessageLimit+1))
	select {
	case err := <-done:
		if !errors.Is(err, transport.ErrTunnelMessageTooBig) {
			t.Fatalf("teardown error = %v, want ErrTunnelMessageTooBig", err)
		}
	case <-ctx.Done():
		t.Fatal("the gateway kept the tunnel open after an oversized message")
	}
}

// A normal disconnect is not reported as a limit violation.
func TestTunnelClosedByThePeerEndsWithoutError(t *testing.T) {
	c, _, done := gatewayTunnel(t, transport.MinTunnelMessageLimit)
	_ = c.Close(websocket.StatusNormalClosure, "bye")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("teardown error = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the gateway kept the tunnel open after the peer closed it")
	}
}

// The floor must admit the largest message yamux writes: one frame body of a
// full stream window. Raising the window without the floor breaks tunnels.
func TestTunnelMessageFloorCoversTheYamuxWindow(t *testing.T) {
	if window := int64(transport.TunnelYamuxConfig().MaxStreamWindowSize); transport.MinTunnelMessageLimit < window {
		t.Fatalf("MinTunnelMessageLimit %d < the tunnel's yamux stream window %d", transport.MinTunnelMessageLimit, window)
	}
}

func TestTunnelMessageLimitDefaultsAndFloor(t *testing.T) {
	if got := transport.TunnelMessageLimit(0); got != transport.DefaultTunnelMessageLimit {
		t.Errorf("TunnelMessageLimit(0) = %d, want the default", got)
	}
	if got := transport.TunnelMessageLimit(1024); got != transport.MinTunnelMessageLimit {
		t.Errorf("TunnelMessageLimit(1024) = %d, want the floor", got)
	}
	if got := transport.TunnelMessageLimit(8 << 20); got != 8<<20 {
		t.Errorf("TunnelMessageLimit(8 MiB) = %d", got)
	}
}
