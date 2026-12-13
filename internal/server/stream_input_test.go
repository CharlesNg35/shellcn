package server_test

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestStreamInputIsValidatedFromItsParams(t *testing.T) {
	h := newHarness(t)
	dial := func(tail string) (string, error) {
		tok := h.mintTicket(t, "op", "c-op", "tester.logs", map[string]string{"tail": tail})
		c, err := h.dialWS(t, "op", "/api/connections/c-op/x/tester.logs?p.tail="+tail+"&ticket="+tok)
		if err != nil {
			return "", err
		}
		defer func() { _ = c.CloseNow() }()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, msg, err := c.Read(ctx)
		return string(msg), err
	}
	got, err := dial("2")
	if err != nil || !strings.Contains(got, "tail=2") {
		t.Fatalf("valid stream input: %q, %v", got, err)
	}
	if _, err := dial("lots"); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("a non-numeric tail should be refused at the upgrade, got %v", err)
	}
}
