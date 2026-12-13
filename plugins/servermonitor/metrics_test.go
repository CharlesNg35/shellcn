package servermonitor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/hostmonitor"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type flakyBackend struct {
	hostmonitor.Backend
	mu      sync.Mutex
	calls   int
	history []map[string]any
}

func (b *flakyBackend) MetricsHistory(context.Context) ([]map[string]any, error) {
	return b.history, nil
}

func (b *flakyBackend) Metrics(context.Context) (map[string]any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	if b.calls == 2 {
		return nil, errors.New("agent unreachable")
	}
	return map[string]any{"cpu": 12.5, "netBytesRecv": uint64(b.calls * 1000)}, nil
}

type lineClient struct {
	ctx context.Context
	mu  sync.Mutex
	out strings.Builder
}

func (c *lineClient) Read([]byte) (int, error) { <-c.ctx.Done(); return 0, io.EOF }
func (c *lineClient) Close() error             { return nil }
func (c *lineClient) Context() context.Context { return c.ctx }
func (c *lineClient) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(p)
}

func (c *lineClient) frames(t *testing.T) []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(c.out.String()), "\n") {
		if line == "" {
			continue
		}
		var f map[string]any
		if err := json.Unmarshal([]byte(line), &f); err != nil {
			t.Fatalf("frame %q: %v", line, err)
		}
		out = append(out, f)
	}
	return out
}

func TestMetricsStreamSurvivesAFailedSample(t *testing.T) {
	s := &Session{backend: &flakyBackend{}, interval: 5 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &lineClient{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, nil, nil, nil)
	done := make(chan error, 1)
	go func() { done <- Metrics(rc, client) }()

	deadline := time.Now().Add(3 * time.Second)
	for len(client.frames(t)) < 4 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Metrics = %v", err)
	}
	frames := client.frames(t)
	if len(frames) < 4 {
		t.Fatalf("stream ended after a failed sample: %d frames", len(frames))
	}
	if frames[1]["metricsAvailable"] != false {
		t.Fatalf("failed sample frame = %v", frames[1])
	}
	if frames[2]["cpu"] != 12.5 || frames[3]["netRecvRate"] == nil {
		t.Fatalf("stream did not recover with rates: %v / %v", frames[2], frames[3])
	}
	for _, f := range frames {
		if _, ok := f["ts"]; !ok {
			t.Fatalf("frame without ts: %v", f)
		}
	}
}

func TestMetricsStreamOpensWithTheAgentHistory(t *testing.T) {
	past := []map[string]any{{"ts": int64(1000), "cpuPct": 5.0}, {"ts": int64(6000), "cpuPct": 7.0}}
	s := &Session{backend: &flakyBackend{history: past}, interval: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &lineClient{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, nil, nil, nil)
	done := make(chan error, 1)
	go func() { done <- Metrics(rc, client) }()

	deadline := time.Now().Add(3 * time.Second)
	for len(client.frames(t)) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("metrics stream after the client left: %v", err)
	}
	frames := client.frames(t)
	if len(frames) < 2 {
		t.Fatalf("frames = %v", frames)
	}
	backfill, ok := frames[0][plugin.MetricsBackfillKey].([]any)
	if !ok || len(backfill) != 2 || backfill[1].(map[string]any)["cpuPct"] != 7.0 {
		t.Fatalf("first frame = %v, want the agent history", frames[0])
	}
	if frames[1]["cpu"] != 12.5 {
		t.Fatalf("live frame after the backfill = %v", frames[1])
	}
}

func TestSeedRatesLetsTheFirstLiveFrameCarryThroughput(t *testing.T) {
	var rates plugin.CounterRates
	seedRates(&rates, []map[string]any{{"ts": float64(1000), "netBytesRecv": float64(1000)}})
	frame := map[string]any{"netBytesRecv": float64(3000)}
	rates.Apply(frame, time.UnixMilli(3000), hostmonitor.MetricRates...)
	if frame["netRecvRate"] != 1000.0 {
		t.Fatalf("first live frame = %v, want a rate from the recorded counter", frame)
	}
}
