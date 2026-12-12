package proxmox

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type metricsClient struct {
	ctx context.Context
	mu  sync.Mutex
	out strings.Builder
}

func (c *metricsClient) Read([]byte) (int, error) { <-c.ctx.Done(); return 0, io.EOF }
func (c *metricsClient) Close() error             { return nil }
func (c *metricsClient) Context() context.Context { return c.ctx }
func (c *metricsClient) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(p)
}

func (c *metricsClient) frames(t *testing.T) []map[string]any {
	t.Helper()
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

func TestGuestMetricsSurviveAFailedPollAndReportRates(t *testing.T) {
	interval := metricsInterval
	metricsInterval = 10 * time.Millisecond
	t.Cleanup(func() { metricsInterval = interval })

	var polls atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/api2/json/version", jsonHandler(`{"data":{"version":"8.1.0","release":"8"}}`))
	mux.HandleFunc("/api2/json/nodes/pve/qemu/100/status/current", func(w http.ResponseWriter, _ *http.Request) {
		n := polls.Add(1)
		if n == 2 {
			http.Error(w, `{"data":null}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":{"cpu":0.25,"cpus":2,"mem":512,"maxmem":1024,"netin":%d,"netout":0,"diskread":0,"diskwrite":0}}`, n*1000)
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &metricsClient{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{}, sess, map[string]string{"node": "pve", "vmid": "100"}, nil, nil)
	done := make(chan error, 1)
	go func() { done <- guestMetrics("qemu")(rc, client) }()

	deadline := time.Now().Add(5 * time.Second)
	for len(client.frames(t)) < 4 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("guest metrics = %v", err)
	}
	frames := client.frames(t)
	if len(frames) < 4 {
		t.Fatalf("stream ended after a failed poll: %d frames", len(frames))
	}
	if frames[1]["metricsAvailable"] != false {
		t.Fatalf("failed poll frame = %v", frames[1])
	}
	rate, ok := frames[3]["netInRate"].(float64)
	if !ok || rate <= 0 {
		t.Fatalf("recovered frame has no netInRate: %v", frames[3])
	}
	for _, f := range frames {
		if _, ok := f["ts"]; !ok {
			t.Fatalf("frame without ts: %v", f)
		}
	}
}
