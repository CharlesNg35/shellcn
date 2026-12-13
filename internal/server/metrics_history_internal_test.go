package server

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func backfillOf(t *testing.T, h *metricsHistories, key string, window time.Duration, now time.Time) []map[string]any {
	t.Helper()
	raw := h.backfill(key, window, now)
	if raw == nil {
		return nil
	}
	var env map[string][]map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("backfill %q: %v", raw, err)
	}
	return env[plugin.MetricsBackfillKey]
}

func TestMetricsHistoryKeepsOnlyTheWindow(t *testing.T) {
	h := newMetricsHistories()
	now := time.UnixMilli(1_000_000)
	for i := 0; i < 10; i++ {
		ts := now.Add(time.Duration(i-9) * time.Second).UnixMilli()
		h.record("k", fmt.Appendf(nil, `{"ts":%d,"cpu":%d}`+"\n", ts, i), 5*time.Second)
	}
	got := backfillOf(t, h, "k", 5*time.Second, now)
	if len(got) != 6 || got[0]["cpu"] != float64(4) || got[5]["cpu"] != float64(9) {
		t.Fatalf("backfill = %v, want samples 4..9", got)
	}
}

func TestMetricsHistorySkipsBackfillsAndStaleFrames(t *testing.T) {
	h := newMetricsHistories()
	h.record("k", []byte(`{"ts":2000,"cpu":1}`), time.Hour)
	h.record("k", []byte(`{"ts":1000,"cpu":2}`), time.Hour)
	h.record("k", []byte(`{"backfill":[{"ts":1500,"cpu":3}]}`), time.Hour)
	h.record("k", []byte(`{"cpu":4}`), time.Hour)
	h.record("k", []byte(`not json`), time.Hour)
	got := backfillOf(t, h, "k", time.Hour, time.UnixMilli(2000))
	if len(got) != 1 || got[0]["cpu"] != float64(1) {
		t.Fatalf("backfill = %v, want only the first frame", got)
	}
}

func TestMetricsHistoryCapsFramesAndStreams(t *testing.T) {
	h := newMetricsHistories()
	for i := 1; i <= maxHistoryFrames+10; i++ {
		h.record("k", fmt.Appendf(nil, `{"ts":%d}`, i), time.Hour)
	}
	if n := len(h.rings["k"].frames); n != maxHistoryFrames {
		t.Fatalf("ring holds %d frames, want %d", n, maxHistoryFrames)
	}
	for i := 0; i < maxHistoryStreams+5; i++ {
		h.record(fmt.Sprintf("s%d", i), []byte(`{"ts":1}`), time.Hour)
	}
	if len(h.rings) != maxHistoryStreams {
		t.Fatalf("%d streams kept, want %d", len(h.rings), maxHistoryStreams)
	}
	if _, ok := h.rings["k"]; ok {
		t.Fatal("the least recently used stream should have been evicted")
	}
}

func TestMetricsHistoryWindowFollowsTheStreamDeclaration(t *testing.T) {
	cases := []struct {
		stream plugin.Stream
		want   time.Duration
	}{
		{plugin.Stream{Kind: plugin.StreamMetrics}, plugin.DefaultMetricsHistory},
		{plugin.Stream{Kind: plugin.StreamMetrics, History: 10 * time.Minute}, 10 * time.Minute},
		{plugin.Stream{Kind: plugin.StreamMetrics, History: plugin.NoMetricsHistory}, 0},
		{plugin.Stream{Kind: plugin.StreamLogs}, 0},
	}
	for _, tc := range cases {
		if got := metricsHistoryWindow(tc.stream); got != tc.want {
			t.Errorf("%+v: window %v, want %v", tc.stream, got, tc.want)
		}
	}
}
