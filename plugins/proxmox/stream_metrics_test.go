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

	"github.com/charlesng35/shellcn/plugins/proxmox/pvefake"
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
		past, ok := f[plugin.MetricsBackfillKey].([]any)
		if !ok {
			out = append(out, f)
			continue
		}
		if len(out) > 0 {
			t.Fatalf("backfill frame after %d live frames", len(out))
		}
		for _, p := range past {
			frame := p.(map[string]any)
			frame[fromBackfill] = true
			out = append(out, frame)
		}
	}
	return out
}

// fromBackfill marks, in the frames a test reads, those that arrived in the
// stream's one backfill frame rather than as live samples.
const fromBackfill = "\x00backfill"

func TestGuestMetricsSurviveAFailedPollAndReportRates(t *testing.T) {
	interval := metricsInterval
	metricsInterval = 10 * time.Millisecond
	t.Cleanup(func() { metricsInterval = interval })

	var polls atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/api2/json/version", pvefake.JSON(`{"data":{"version":"8.1.0","release":"8"}}`))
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

// streamMetrics runs a metrics handler against the fake until want frames
// arrived (or a few seconds passed), then stops it the way a closing panel does.
func streamMetrics(t *testing.T, h http.Handler, handler plugin.StreamHandler, params map[string]string, want int) []map[string]any {
	t.Helper()
	interval := metricsInterval
	metricsInterval = 10 * time.Millisecond
	t.Cleanup(func() { metricsInterval = interval })

	srv := httptest.NewTLSServer(h)
	defer srv.Close()
	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &metricsClient{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{}, sess, params, nil, nil)
	done := make(chan error, 1)
	go func() { done <- handler(rc, client) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(client.frames(t)) < want && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("metrics stream = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("metrics stream did not stop when its context was cancelled")
	}
	return client.frames(t)
}

// rrdRows reads the fake's raw RRD answer, the reference the frames are checked against.
func rrdRows(t *testing.T, h http.Handler, path string) []map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api2/json"+path+"?timeframe=hour&cf=AVERAGE", nil))
	var out struct{ Data []map[string]any }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data
}

func historyOf(frames []map[string]any) (history, live []map[string]any) {
	for i, f := range frames {
		if f[fromBackfill] != true {
			return frames[:i], frames[i:]
		}
	}
	return frames, nil
}

func TestNodeMetricsOpenWithTheLastHourOfRRDHistory(t *testing.T) {
	fake := pvefake.New()
	var query atomic.Value
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/rrddata") {
			query.Store(r.URL.RawQuery)
		}
		fake.ServeHTTP(w, r)
	})
	rows := rrdRows(t, fake, "/nodes/pve/rrddata")
	frames := streamMetrics(t, h, nodeMetrics, map[string]string{"node": "pve"}, len(rows)+2)

	if q, _ := query.Load().(string); q != "cf=AVERAGE&timeframe=hour" && q != "timeframe=hour&cf=AVERAGE" {
		t.Fatalf("rrddata query = %q, want the hourly average", q)
	}
	history, live := historyOf(frames)
	// The newest slot is the minute in progress, which has no sample yet.
	if len(history) != len(rows)-1 || len(live) == 0 {
		t.Fatalf("got %d history and %d live frames, want %d then live ones", len(history), len(live), len(rows)-1)
	}
	for i, f := range history {
		row := rows[i]
		if f["ts"] != row["time"].(float64)*1000 {
			t.Fatalf("history frame %d ts = %v, want slot %v in ms", i, f["ts"], row["time"])
		}
		if f["cpu"] != round1(row["cpu"].(float64)*100) || f["cpuTotal"] != 4.0 {
			t.Fatalf("history frame %d cpu = %v of %v, want %v%% of 4", i, f["cpu"], f["cpuTotal"], row["cpu"])
		}
		if f["mem"] != round1(row["memused"].(float64)/row["memtotal"].(float64)*100) {
			t.Fatalf("history frame %d mem = %v, want memused/memtotal", i, f["mem"])
		}
	}
	if live[0]["cpuTotal"] != 4.0 {
		t.Fatalf("live node frame cpuTotal = %v, want the node's cpuinfo.cpus", live[0]["cpuTotal"])
	}
	assertMonotonic(t, frames)
}

func TestGuestHistoryCarriesRRDRatesAndNoCounters(t *testing.T) {
	fake := pvefake.New()
	rows := rrdRows(t, fake, "/nodes/pve/qemu/100/rrddata")
	frames := streamMetrics(t, fake, guestMetrics("qemu"), map[string]string{"node": "pve", "vmid": "100"}, len(rows)+3)
	history, live := historyOf(frames)
	if len(history) != len(rows)-1 || len(live) < 3 {
		t.Fatalf("got %d history and %d live frames", len(history), len(live))
	}
	for i, f := range history {
		row := rows[i]
		for col, rate := range map[string]string{"netin": "netInRate", "netout": "netOutRate", "diskread": "diskReadRate", "diskwrite": "diskWriteRate"} {
			if f[rate] != round1(row[col].(float64)) {
				t.Fatalf("history frame %d %s = %v, want the RRD's %s %v bytes/s", i, rate, f[rate], col, row[col])
			}
		}
		for _, counter := range []string{"netIn", "netOut", "diskRead", "diskWrite", "uptime"} {
			if _, ok := f[counter]; ok {
				t.Fatalf("history frame %d carries %s, which is not in the RRD: %v", i, counter, f)
			}
		}
	}
	// Live rates are counter deltas over the plugin's own sample times. The
	// fake reads its counters when a request arrives, which request latency
	// shifts by milliseconds, so the rate is checked against the frames' own
	// ts: each is the sample time truncated to the millisecond, which bounds
	// the interval the plugin divided by to within 1ms of the ts difference.
	for i := 1; i < len(live); i++ {
		rate, ok := live[i]["netInRate"].(float64)
		bytes := numFloat(live[i]["netIn"]) - numFloat(live[i-1]["netIn"])
		ms := numFloat(live[i]["ts"]) - numFloat(live[i-1]["ts"])
		if !ok || bytes <= 0 || ms < 2 {
			t.Fatalf("live frame %d: netInRate %v over %v bytes in %vms", i, live[i]["netInRate"], bytes, ms)
		}
		if low, high := bytes/(ms+1)*1000, bytes/(ms-1)*1000; rate < low || rate > high {
			t.Fatalf("live netInRate = %.0f, want %v bytes over %v±1ms in bytes per second (%.0f-%.0f)", rate, bytes, ms, low, high)
		}
	}
	assertMonotonic(t, frames)
}

func assertMonotonic(t *testing.T, frames []map[string]any) {
	t.Helper()
	for i := 1; i < len(frames); i++ {
		if frames[i]["ts"].(float64) <= frames[i-1]["ts"].(float64) {
			t.Fatalf("frame %d ts %v is not after frame %d ts %v", i, frames[i]["ts"], i-1, frames[i-1]["ts"])
		}
	}
}

func TestASlowRRDDoesNotHoldBackLiveSamples(t *testing.T) {
	timeout := rrdTimeout
	rrdTimeout = 50 * time.Millisecond
	t.Cleanup(func() { rrdTimeout = timeout })

	fake := pvefake.New()
	fake.Handle("GET /nodes/{node}/rrddata", func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	})
	frames := streamMetrics(t, fake, nodeMetrics, map[string]string{"node": "pve"}, 2)
	if len(frames) < 2 || frames[0]["uptime"] == nil {
		t.Fatalf("frames = %v, want live samples once the RRD fetch timed out", frames)
	}
}

func TestAFailedRRDStartsWithLiveSamples(t *testing.T) {
	fake := pvefake.New()
	fake.Handle("GET /nodes/{node}/rrddata", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"data":null}`, http.StatusInternalServerError)
	})
	frames := streamMetrics(t, fake, nodeMetrics, map[string]string{"node": "pve"}, 2)
	if len(frames) < 2 || frames[0]["uptime"] == nil || frames[0]["metricsAvailable"] == false {
		t.Fatalf("frames = %v, want live samples without an error frame", frames)
	}
}

type closedClient struct{ metricsClient }

func (c *closedClient) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestAPanelClosedDuringHistoryEndsTheStreamCleanly(t *testing.T) {
	srv := httptest.NewTLSServer(pvefake.New())
	defer srv.Close()
	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	client := &closedClient{metricsClient{ctx: gone}}
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, sess, map[string]string{"node": "pve"}, nil, nil)
	if err := nodeMetrics(rc, client); err != nil {
		t.Fatalf("closing the panel mid-history = %v, want a clean end", err)
	}
}
