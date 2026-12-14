package plugin_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type frameClient struct {
	ctx    context.Context
	mu     sync.Mutex
	frames []map[string]any
}

func (c *frameClient) Read([]byte) (int, error) { <-c.ctx.Done(); return 0, io.EOF }
func (c *frameClient) Close() error             { return nil }
func (c *frameClient) Context() context.Context { return c.ctx }
func (c *frameClient) Write(p []byte) (int, error) {
	sc := bufio.NewScanner(bytes.NewReader(p))
	c.mu.Lock()
	defer c.mu.Unlock()
	for sc.Scan() {
		var f map[string]any
		if err := json.Unmarshal(sc.Bytes(), &f); err != nil {
			return 0, err
		}
		c.frames = append(c.frames, f)
	}
	return len(p), nil
}

func (c *frameClient) snapshot() []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]map[string]any(nil), c.frames...)
}

func TestServeMetricsSurvivesFailedSamplesAndStampsTime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &frameClient{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, nil, nil, nil, nil)
	var calls int
	sample := func(context.Context, time.Time) (map[string]any, error) {
		calls++
		if calls == 2 {
			return nil, errors.New("agent hiccup")
		}
		if calls == 3 {
			return nil, fmt.Errorf("%w: %w", plugin.ErrAgentUnavailable, errors.New("session shutdown"))
		}
		return map[string]any{"cpu": float64(calls)}, nil
	}
	done := make(chan error, 1)
	go func() { done <- plugin.ServeMetrics(rc, client, 5*time.Millisecond, sample) }()

	deadline := time.Now().Add(3 * time.Second)
	for len(client.snapshot()) < 5 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("ServeMetrics = %v", err)
	}
	frames := client.snapshot()
	if len(frames) < 5 {
		t.Fatalf("got %d frames, want the stream to keep going after failures", len(frames))
	}
	for i, f := range frames {
		if ts, ok := f["ts"].(float64); !ok || ts <= 0 {
			t.Fatalf("frame %d has no ts: %v", i, f)
		}
	}
	if frames[1]["metricsAvailable"] != false || frames[1]["message"] != "agent hiccup" {
		t.Fatalf("failed sample frame = %v", frames[1])
	}
	if frames[2]["message"] != plugin.AgentOfflineMessage {
		t.Fatalf("a lost agent must read as offline, not its tunnel error: %v", frames[2])
	}
	if frames[3]["cpu"] != float64(4) || frames[3]["metricsAvailable"] != nil {
		t.Fatalf("recovered frame = %v", frames[3])
	}
}

func TestServeMetricsStampsTheTimeTheSampleStarted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &frameClient{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, nil, nil, nil, nil)
	started := make(chan time.Time, 1)
	sample := func(_ context.Context, at time.Time) (map[string]any, error) {
		started <- at
		time.Sleep(40 * time.Millisecond)
		return map[string]any{"cpu": 1.0}, nil
	}
	done := make(chan error, 1)
	go func() { done <- plugin.ServeMetrics(rc, client, time.Hour, sample) }()
	at := <-started
	deadline := time.Now().Add(2 * time.Second)
	for len(client.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("ServeMetrics after the client left: %v", err)
	}
	frames := client.snapshot()
	if len(frames) != 1 || frames[0]["ts"] != float64(at.UnixMilli()) {
		t.Fatalf("frames = %v, want ts %d (when sampling started)", frames, at.UnixMilli())
	}
}

func TestServeMetricsKeepsSamplerTimestamp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &frameClient{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, nil, nil, nil, nil)
	sample := func(context.Context, time.Time) (map[string]any, error) {
		cancel()
		return map[string]any{"ts": float64(42)}, nil
	}
	_ = plugin.ServeMetrics(rc, client, time.Hour, sample)
	for _, f := range client.snapshot() {
		if f["ts"] != float64(42) {
			t.Fatalf("ts overwritten: %v", f)
		}
	}
}

func TestCounterRates(t *testing.T) {
	var r plugin.CounterRates
	pairs := []plugin.RatePair{{Counter: "rx", Rate: "rxRate"}}
	t0 := time.Unix(100, 0)
	first := map[string]any{"rx": uint64(1000)}
	r.Apply(first, t0, pairs...)
	if _, ok := first["rxRate"]; ok {
		t.Fatal("rate on the first sample")
	}
	second := map[string]any{"rx": uint64(3000)}
	r.Apply(second, t0.Add(2*time.Second), pairs...)
	if second["rxRate"] != float64(1000) {
		t.Fatalf("rate = %v, want 1000", second["rxRate"])
	}
	reset := map[string]any{"rx": uint64(10)}
	r.Apply(reset, t0.Add(3*time.Second), pairs...)
	if _, ok := reset["rxRate"]; ok {
		t.Fatal("rate across a counter reset")
	}
	after := map[string]any{"rx": uint64(110)}
	r.Apply(after, t0.Add(4*time.Second), pairs...)
	if after["rxRate"] != float64(100) {
		t.Fatalf("rate after reset = %v, want 100", after["rxRate"])
	}
}

func TestWriteMetricsBackfillSendsOneFrame(t *testing.T) {
	var buf bytes.Buffer
	if err := plugin.WriteMetricsBackfill(&buf, nil); err != nil || buf.Len() != 0 {
		t.Fatalf("empty backfill wrote %q, %v", buf.String(), err)
	}
	past := []map[string]any{{"ts": 1, "cpu": 2}, {"ts": 3, "cpu": 4}}
	if err := plugin.WriteMetricsBackfill(&buf, past); err != nil {
		t.Fatal(err)
	}
	var env map[string][]map[string]float64
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("frame %q: %v", buf.String(), err)
	}
	if got := env[plugin.MetricsBackfillKey]; len(got) != 2 || got[1]["cpu"] != 4 {
		t.Fatalf("backfill = %v", env)
	}
}

func TestServeMetricsSendsAPartialSampleWithItsValues(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &frameClient{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, nil, nil, nil, nil)
	var calls int
	sample := func(context.Context, time.Time) (map[string]any, error) {
		calls++
		if calls == 1 {
			return map[string]any{"cpu": 1.0}, plugin.PartialSample(errors.New("node b did not answer"))
		}
		if calls == 2 {
			return nil, plugin.PartialSample(errors.New("no node answered"))
		}
		return map[string]any{"cpu": 3.0}, nil
	}
	done := make(chan error, 1)
	go func() { done <- plugin.ServeMetrics(rc, client, 5*time.Millisecond, sample) }()
	deadline := time.Now().Add(3 * time.Second)
	for len(client.snapshot()) < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("ServeMetrics = %v", err)
	}
	frames := client.snapshot()
	if len(frames) < 3 {
		t.Fatalf("got %d frames", len(frames))
	}
	if frames[0]["cpu"] != 1.0 || frames[0]["metricsPartial"] != true || frames[0]["message"] != "node b did not answer" || frames[0]["metricsAvailable"] != nil {
		t.Fatalf("partial frame = %v", frames[0])
	}
	if frames[1]["metricsAvailable"] != false || frames[1]["metricsPartial"] != nil {
		t.Fatalf("a partial sample with no values is unavailable: %v", frames[1])
	}
	if frames[2]["metricsPartial"] != nil || frames[2]["cpu"] != 3.0 {
		t.Fatalf("full frame = %v", frames[2])
	}
	if plugin.PartialSample(nil) != nil {
		t.Fatal("PartialSample(nil) must be nil")
	}
}
