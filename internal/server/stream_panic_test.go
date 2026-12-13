package server_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A stream handler that panics ends its own stream with a ref the audit row
// shares, and the gateway goes on serving.
func TestStreamHandlerPanicClosesOnlyThatStream(t *testing.T) {
	h := newHarness(t)
	tok := h.mintTicket(t, "op", "c-op", "tester.panic", nil)
	c, err := h.dialWS(t, "op", "/api/connections/c-op/x/tester.panic?ticket="+tok)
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
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != websocket.StatusInternalError {
		t.Fatalf("close = %v, want 1011", err)
	}
	ref := strings.TrimSuffix(strings.TrimPrefix(ce.Reason, "Internal Server Error (ref "), ")")
	if ref == "" || ref == ce.Reason {
		t.Fatalf("close reason %q carries no ref", ce.Reason)
	}
	if row := auditRowWithRef(t, h, "/api/admin/users/op/audit", "admin", "tester.panic", ref); !strings.Contains(row.Error, "panic") {
		t.Fatalf("the audit row does not name the panic: %s", row.raw)
	}
	if s := openSink(t, h, "op", "c-op"); s == nil {
		t.Fatal("the gateway stopped serving streams after a handler panic")
	}
}
