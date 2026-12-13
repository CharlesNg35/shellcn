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
	mu    sync.Mutex
	calls int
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
