package server_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/server"
)

func TestWSOversizedMessageClosesTheStream(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.StreamMessageLimit = 100 })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sink := func() *websocket.Conn {
		tok := h.mintTicket(t, "op", "c-op", "tester.sink", nil)
		c, err := h.dialWS(t, "op", "/api/connections/c-op/x/tester.sink?ticket="+tok)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		t.Cleanup(func() { _ = c.CloseNow() })
		return c
	}

	c := sink()
	_ = c.Write(ctx, websocket.MessageText, []byte(strings.Repeat("[", 900)))
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
		t.Fatalf("read after an oversized message = %v, want close %d", err, websocket.StatusMessageTooBig)
	}

	again := sink()
	if err := again.Write(ctx, websocket.MessageText, []byte(strings.Repeat("x", 100))); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := again.Close(websocket.StatusNormalClosure, ""); err != nil && websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Fatalf("a message at the limit was refused: %v", err)
	}
}
