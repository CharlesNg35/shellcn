package redis

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestInfiniteScoresTravelAsText(t *testing.T) {
	s, m := memorySession(t, 10)
	_, _ = m.ZAdd("z", math.Inf(1), "top")
	_, _ = m.ZAdd("z", math.Inf(-1), "bottom")
	_, _ = m.ZAdd("z", 1.5, "mid")

	page, err := callRoute(s, listMembers, map[string]string{"key": "z"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(page)
	if err != nil {
		t.Fatalf("members with infinite scores must serialise: %v", err)
	}
	if !strings.Contains(string(raw), `"score":"inf"`) || !strings.Contains(string(raw), `"score":"-inf"`) || !strings.Contains(string(raw), `"score":1.5`) {
		t.Fatalf("scores = %s", raw)
	}
	detail := readDetail(t, s, map[string]string{"key": "z"})
	raw, err = json.Marshal(detail)
	if err != nil || !strings.Contains(string(raw), `"inf"`) {
		t.Fatalf("key read must serialise infinite scores: %s %v", raw, err)
	}
	// What the editor shows can be saved back unchanged.
	value, _ := json.Marshal(detail.Value)
	if _, err := callRoute(s, writeKey, map[string]string{"key": "z"}, map[string]any{"type": "zset", "value": string(value)}); err != nil {
		t.Fatal(err)
	}
	if score, _ := m.ZScore("z", "top"); !math.IsInf(score, 1) {
		t.Fatalf("top = %v after a round trip", score)
	}
	if err := writeMember(s, "z", map[string]any{"type": "zset", "member": "mid", "previous": "mid", "score": "-inf"}); err != nil {
		t.Fatal(err)
	}
	if score, _ := m.ZScore("z", "mid"); !math.IsInf(score, -1) {
		t.Fatalf("mid = %v", score)
	}
}

func TestMemberEditsAreCheckedInsideTheWrite(t *testing.T) {
	s, m := memorySession(t, 10)
	m.HSet("h", "a", "1")
	m.HSet("h", "b", "2")
	m.SetTTL("h", time.Hour)

	err := writeMember(s, "h", map[string]any{"type": "hash", "member": "x", "previous": "gone", "value": "v"})
	if !errors.Is(err, plugin.ErrConflict) || m.HGet("h", "x") != "" {
		t.Fatalf("editing a member someone deleted must conflict, not bring it back: %v", err)
	}
	if err := writeMember(s, "h", map[string]any{"type": "hash", "member": "a", "value": "new"}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("adding a field that exists must conflict, got %v", err)
	}
	if m.HGet("h", "a") != "1" {
		t.Fatal("the existing field was overwritten")
	}
	// Renaming the only field keeps the key and its TTL.
	m.HDel("h", "b")
	if err := writeMember(s, "h", map[string]any{"type": "hash", "member": "z", "previous": "a", "value": "1"}); err != nil {
		t.Fatal(err)
	}
	if m.HGet("h", "z") != "1" || m.TTL("h") != time.Hour {
		t.Fatalf("rename lost data or TTL: z=%q ttl=%v", m.HGet("h", "z"), m.TTL("h"))
	}
	_ = m.Set("str", "v")
	if err := writeMember(s, "str", map[string]any{"type": "list", "member": "x"}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("appending to a key of another type must conflict, got %v", err)
	}
	if err := writeMember(s, "none", map[string]any{"type": "list", "member": "x"}); !errors.Is(err, plugin.ErrNotFound) || m.Exists("none") {
		t.Fatalf("appending must not create a key, got %v", err)
	}
}
