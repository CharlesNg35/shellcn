package server_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type sampleFrame struct {
	N        int           `json:"n"`
	TS       int64         `json:"ts"`
	Backfill []sampleFrame `json:"backfill"`
}

func readSamples(t *testing.T, c *websocket.Conn, n int) []sampleFrame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out := make([]sampleFrame, 0, n)
	for len(out) < n {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read frame %d: %v", len(out), err)
		}
		var f sampleFrame
		if err := json.Unmarshal(data, &f); err != nil {
			t.Fatalf("frame %q: %v", data, err)
		}
		out = append(out, f)
	}
	return out
}

func TestMetricsStreamReplaysTheSessionHistoryOnSubscribe(t *testing.T) {
	h := newHarness(t)
	open := func() *websocket.Conn {
		tok := h.mintTicket(t, "op", "c-internal", "internal.samples", nil)
		c, err := h.dialWS(t, "op", "/api/connections/c-internal/x/internal.samples?ticket="+tok)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		return c
	}

	first := open()
	live := readSamples(t, first, 5)
	for _, f := range live {
		if f.Backfill != nil || f.TS == 0 {
			t.Fatalf("a first viewer must get live frames only, got %+v", f)
		}
	}
	_ = first.Close(websocket.StatusNormalClosure, "")

	second := open()
	defer func() { _ = second.CloseNow() }()
	frames := readSamples(t, second, 2)
	backfill := frames[0].Backfill
	if len(backfill) < len(live) {
		t.Fatalf("backfill has %d frames, want at least the %d seen before", len(backfill), len(live))
	}
	for i, f := range live {
		if backfill[i].N != f.N || backfill[i].TS != f.TS {
			t.Fatalf("backfill[%d] = %+v, want %+v", i, backfill[i], f)
		}
	}
	for i := 1; i < len(backfill); i++ {
		if backfill[i].TS <= backfill[i-1].TS {
			t.Fatalf("backfill is not oldest first: %+v", backfill)
		}
	}
	if frames[1].Backfill != nil || frames[1].TS < backfill[len(backfill)-1].TS {
		t.Fatalf("live frames must follow the backfill: %+v", frames[1])
	}
}
