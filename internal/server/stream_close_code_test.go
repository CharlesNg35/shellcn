package server_test

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A stream that fails for a client-side reason closes with 4000 + the HTTP
// status, so the viewer can tell a retry would fail the same way.
func TestStreamFailureCloseCodeCarriesTheClientErrorStatus(t *testing.T) {
	h := newHarness(t)
	tok := h.mintTicket(t, "op", "c-internal", "internal.badlogs", nil)
	c, err := h.dialWS(t, "op", "/api/connections/c-internal/x/internal.badlogs?ticket="+tok)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		if _, _, err = c.Read(ctx); err != nil {
			break
		}
	}
	if got := websocket.CloseStatus(err); got != 4400 {
		t.Fatalf("close status = %d (%v), want 4400", got, err)
	}
}
