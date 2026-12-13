package dockerengine

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func TestMemoryUsageMatchesDockerCLI(t *testing.T) {
	cases := []struct {
		name  string
		stats container.MemoryStats
		want  uint64
	}{
		{"cgroup v1 subtracts total_inactive_file", container.MemoryStats{Usage: 1000, Stats: map[string]uint64{"total_inactive_file": 300, "cache": 600}}, 700},
		{"cgroup v1 inactive larger than usage", container.MemoryStats{Usage: 100, Stats: map[string]uint64{"total_inactive_file": 300}}, 100},
		{"cgroup v2 subtracts inactive_file", container.MemoryStats{Usage: 1000, Stats: map[string]uint64{"inactive_file": 250, "file": 900}}, 750},
		{"cgroup v2 inactive larger than usage", container.MemoryStats{Usage: 100, Stats: map[string]uint64{"inactive_file": 300}}, 100},
		{"no stats", container.MemoryStats{Usage: 1000}, 1000},
	}
	for _, tc := range cases {
		if got := memoryUsage(tc.stats); got != tc.want {
			t.Errorf("%s: memoryUsage = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestStatsTrackerStampsSampleTimeAndRates(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	sample := func(at time.Time, rx, read uint64) container.StatsResponse {
		return container.StatsResponse{
			Read:       at,
			Networks:   map[string]container.NetworkStats{"eth0": {RxBytes: rx, TxBytes: rx / 2}},
			BlkioStats: container.BlkioStats{IoServiceBytesRecursive: []container.BlkioStatEntry{{Op: "read", Value: read}, {Op: "write", Value: read / 4}}},
		}
	}
	var tr statsTracker
	first := tr.next(sample(t0, 1000, 4000))
	if first["ts"] != t0.UnixMilli() {
		t.Fatalf("ts = %v, want %d", first["ts"], t0.UnixMilli())
	}
	if _, ok := first["netRxRate"]; ok {
		t.Fatal("rate on the first sample")
	}
	second := tr.next(sample(t0.Add(2*time.Second), 5000, 8000))
	want := map[string]float64{"netRxRate": 2000, "netTxRate": 1000, "blkReadRate": 2000, "blkWriteRate": 500}
	for key, v := range want {
		if second[key] != v {
			t.Fatalf("%s = %v, want %v (frame %v)", key, second[key], v, second)
		}
	}
	if second["netRx"] != uint64(5000) {
		t.Fatalf("cumulative netRx = %v, want 5000", second["netRx"])
	}
	restarted := tr.next(sample(t0.Add(3*time.Second), 10, 10))
	if _, ok := restarted["netRxRate"]; ok {
		t.Fatal("rate across a counter reset")
	}
}
