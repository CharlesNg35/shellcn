package redis

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func memoryRows(t *testing.T, s *Session, handle plugin.Handler) []map[string]any {
	t.Helper()
	out, err := callRoute(s, handle, nil, nil)
	if err != nil {
		t.Fatalf("memory route: %v", err)
	}
	return out.(plugin.Page[map[string]any]).Items
}

func TestMemoryAnalysisRanksKeysAndPrefixes(t *testing.T) {
	s, m := memorySession(t, 100)
	_ = m.Set("cache:big", strings.Repeat("x", 50000))
	_ = m.Set("cache:small", "x")
	for i := range 20 {
		_ = m.Set(fmt.Sprintf("user:%d", i), "profile")
	}
	_ = m.Set("plain", "y")

	keys := memoryRows(t, s, listBigKeys)
	if len(keys) == 0 || keys[0]["key"] != "cache:big" {
		t.Fatalf("biggest key first, got %v", keys[:min(3, len(keys))])
	}
	if keys[0]["items"] != int64(50000) || keys[0]["type"] != "string" {
		t.Fatalf("big key row = %#v", keys[0])
	}
	prefixes := memoryRows(t, s, listMemoryPrefixes)
	got := map[string]map[string]any{}
	for _, row := range prefixes {
		got[row["prefix"].(string)] = row
	}
	if got["user:*"]["keys"] != int64(20) || got["cache:*"]["keys"] != int64(2) || got[noPrefix]["keys"] != int64(1) {
		t.Fatalf("prefix counts = %v", prefixes)
	}
	if prefixes[0]["prefix"] != "cache:*" {
		t.Fatalf("largest prefix first, got %v", prefixes[0])
	}
}

func TestMemoryAnalysisIsBoundedAndNeverUsesKeys(t *testing.T) {
	s, m := memorySession(t, 100)
	batch := make([]string, memoryScanBatch)
	for i := range batch {
		batch[i] = fmt.Sprintf("k:%d", i)
		_ = m.Set(batch[i], "v")
	}
	// An endless keyspace: every SCAN hands back a full batch and a new cursor.
	scans := 0
	prev := memoryScanner
	memoryScanner = func(_ context.Context, _ *redisclient.Client, cursor uint64, _ string, count int64) ([]string, uint64, error) {
		scans++
		if count != memoryScanBatch {
			return nil, 0, fmt.Errorf("SCAN COUNT %d, want %d", count, memoryScanBatch)
		}
		return batch, cursor + 1, nil
	}
	t.Cleanup(func() { memoryScanner = prev })

	sr := &scopedRedis{session: s, client: s.client}
	analysis, err := sampleMemory(context.Background(), sr)
	if err != nil {
		t.Fatalf("sample: %v", err)
	}
	if analysis.complete || analysis.scanned != memorySampleKeys || scans != memorySampleKeys/memoryScanBatch {
		t.Fatalf("sampled %d keys in %d scans (complete=%v), want a partial sample of %d", analysis.scanned, scans, analysis.complete, memorySampleKeys)
	}
	if len(analysis.top) > memoryTopKeys {
		t.Fatalf("kept %d top keys, cap is %d", len(analysis.top), memoryTopKeys)
	}
}

func TestMemoryAnalysisStopsWhenTheCallerLeaves(t *testing.T) {
	s, m := memorySession(t, 100)
	_ = m.Set("a", "1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := sampleMemory(ctx, &scopedRedis{session: s, client: s.client})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled analysis = %v, want context.Canceled", err)
	}
}
