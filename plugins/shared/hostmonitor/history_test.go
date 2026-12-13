package hostmonitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
)

func TestHistoryKeepsTheWindowOldestFirst(t *testing.T) {
	h := NewHistory(10 * time.Second)
	start := time.Unix(1000, 0)
	for i := 0; i < 20; i++ {
		at := start.Add(time.Duration(i) * time.Second)
		h.add(map[string]any{"ts": at.UnixMilli(), "n": i}, at)
	}
	frames := h.Frames()
	if len(frames) != 11 || frames[0]["n"] != 9 || frames[10]["n"] != 19 {
		t.Fatalf("frames = %v, want samples 9..19", frames)
	}
}

func TestHistoryRunRecordsRatesAndCPU(t *testing.T) {
	h := NewHistory(time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.Run(ctx, NewLocal(Options{}), 20*time.Millisecond); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(h.Frames()) < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	frames := h.Frames()
	if len(frames) < 3 {
		t.Fatalf("recorded %d frames", len(frames))
	}
	last := frames[len(frames)-1]
	if _, ok := last["ts"].(int64); !ok {
		t.Fatalf("frame without ts: %v", last)
	}
	if _, ok := last["cpuPct"]; !ok {
		t.Fatalf("frame without cpu: %v", last)
	}
}

func TestCPUBusyIsTheNonIdleShareOfTheDelta(t *testing.T) {
	var c cpuBusy
	if _, ok := c.next(cpu.TimesStat{User: 10, Idle: 90}); ok {
		t.Fatal("the first sample has no delta")
	}
	pct, ok := c.next(cpu.TimesStat{User: 40, Idle: 160, Iowait: 0})
	if !ok || pct < 29.9 || pct > 30.1 {
		t.Fatalf("busy = %v, want 30", pct)
	}
}

func TestRemoteHistoryFromAnAgentWithoutARecorder(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	frames, err := NewRemote(srv.URL, srv.Client()).MetricsHistory(context.Background())
	if err != nil || frames != nil {
		t.Fatalf("MetricsHistory = %v, %v; want none and no error", frames, err)
	}
}

func TestHandlerServesTheHistory(t *testing.T) {
	h := NewHistory(time.Hour)
	at := time.Now()
	h.add(map[string]any{"ts": at.UnixMilli(), "cpuPct": 3.5}, at)
	srv := httptest.NewServer(Handler(NewLocal(Options{History: h})))
	defer srv.Close()
	frames, err := NewRemote(srv.URL, srv.Client()).MetricsHistory(context.Background())
	if err != nil || len(frames) != 1 || frames[0]["cpuPct"] != 3.5 {
		t.Fatalf("MetricsHistory = %v, %v", frames, err)
	}
}
