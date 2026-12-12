package server_test

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func waitUntil(t *testing.T, within time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cond()
}

// A browser closing a server-push stream sends a close frame and keeps the TCP
// connection open while it waits for the reply. The server must notice that
// frame and stop the handler (and its upstream polling) at once, not when a
// later write finally fails.
func TestServerPushStreamsStopWhenClientCloses(t *testing.T) {
	for _, route := range []string{"internal.metrics", "internal.task"} {
		t.Run(route, func(t *testing.T) {
			h := newHarness(t)
			if !waitUntil(t, time.Second, func() bool { return upstreamPollers.Load() == 0 }) {
				t.Fatalf("pollers from an earlier test still running: %d", upstreamPollers.Load())
			}
			tok := h.mintTicket(t, "op", "c-internal", route, nil)
			baseline := runtime.NumGoroutine()
			c, err := h.dialWS(t, "op", "/api/connections/c-internal/x/"+route+"?ticket="+tok)
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if _, _, err := c.Read(ctx); err != nil {
				t.Fatalf("first frame: %v", err)
			}
			if upstreamPollers.Load() != 1 {
				t.Fatalf("pollers = %d, want 1", upstreamPollers.Load())
			}

			closed := make(chan error, 1)
			go func() { closed <- c.Close(websocket.StatusNormalClosure, "tab closed") }()

			if !waitUntil(t, time.Second, func() bool { return upstreamPollers.Load() == 0 }) {
				t.Fatalf("handler still polling 1s after the client closed")
			}
			select {
			case <-closed:
			case <-time.After(2 * time.Second):
				t.Fatal("server never answered the close handshake")
			}
			if !waitUntil(t, 3*time.Second, func() bool { return runtime.NumGoroutine() <= baseline }) {
				t.Fatalf("goroutines = %d after close, baseline %d", runtime.NumGoroutine(), baseline)
			}
		})
	}
}
