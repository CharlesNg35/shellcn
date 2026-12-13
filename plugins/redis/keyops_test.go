package redis

import (
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestExpireSetsAndClearsTheTTL(t *testing.T) {
	s, m := memorySession(t, 100)
	_ = m.Set("session:1", "v")

	if _, err := callRoute(s, expireKey, map[string]string{"key": "session:1"}, map[string]any{"ttl": 90}); err != nil {
		t.Fatalf("expire: %v", err)
	}
	if got := m.TTL("session:1"); got != 90*time.Second {
		t.Fatalf("ttl on the server = %v, want 90s", got)
	}
	if _, err := callRoute(s, expireKey, map[string]string{"key": "session:1"}, map[string]any{"ttl": 0}); err != nil {
		t.Fatalf("persist: %v", err)
	}
	if got := m.TTL("session:1"); got != 0 {
		t.Fatalf("ttl after persist = %v, want none", got)
	}
	if _, err := callRoute(s, expireKey, map[string]string{"key": "missing"}, map[string]any{"ttl": 5}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("expire of a missing key = %v, want not found", err)
	}
	if _, err := callRoute(s, expireKey, map[string]string{"key": "missing"}, map[string]any{"ttl": -1}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("persist of a missing key = %v, want not found", err)
	}
}

func TestRenameNeverReplacesAnotherKey(t *testing.T) {
	s, m := memorySession(t, 100)
	_ = m.Set("a", "1")
	_ = m.Set("b", "2")

	if _, err := callRoute(s, renameKey, map[string]string{"key": "a"}, map[string]any{"to": "b"}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("rename onto an existing key = %v, want conflict", err)
	}
	if v, _ := m.Get("b"); v != "2" {
		t.Fatalf("the existing key was replaced: %q", v)
	}
	out, err := callRoute(s, renameKey, map[string]string{"key": "a"}, map[string]any{"to": "c"})
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if out.(keyTargetResult).Key != "c" || m.Exists("a") {
		t.Fatalf("rename result %#v, a still exists: %v", out, m.Exists("a"))
	}
	if v, _ := m.Get("c"); v != "1" {
		t.Fatalf("renamed value = %q", v)
	}
	if _, err := callRoute(s, renameKey, map[string]string{"key": "c"}, map[string]any{"to": "c"}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("rename to itself = %v, want invalid input", err)
	}
	if _, err := callRoute(s, renameKey, map[string]string{"key": "gone"}, map[string]any{"to": "d"}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("rename of a missing key = %v, want not found", err)
	}
}

func TestDuplicateCopiesValueAndTTL(t *testing.T) {
	s, m := memorySession(t, 100)
	_, _ = m.SetAdd("tags", "x", "y")
	m.SetTTL("tags", time.Minute)
	_ = m.Set("taken", "keep")

	if _, err := callRoute(s, copyKey, map[string]string{"key": "tags"}, map[string]any{"to": "tags:copy"}); err != nil {
		t.Fatalf("copy: %v", err)
	}
	members, _ := m.Members("tags:copy")
	sort.Strings(members)
	if len(members) != 2 || members[0] != "x" || members[1] != "y" {
		t.Fatalf("copied members = %v", members)
	}
	if m.TTL("tags:copy") <= 0 {
		t.Fatal("the copy lost its expiry")
	}
	if _, err := callRoute(s, copyKey, map[string]string{"key": "tags"}, map[string]any{"to": "taken"}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("copy onto an existing key = %v, want conflict", err)
	}
	if v, _ := m.Get("taken"); v != "keep" {
		t.Fatalf("copy replaced an existing key: %q", v)
	}
	if _, err := callRoute(s, copyKey, map[string]string{"key": "nope"}, map[string]any{"to": "other"}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("copy of a missing key = %v, want not found", err)
	}
}

func TestKeyOpsRespectReadOnly(t *testing.T) {
	s, m := memorySession(t, 100)
	s.opts.ReadOnly = true
	_ = m.Set("a", "1")
	for name, handle := range map[string]plugin.Handler{"expire": expireKey, "rename": renameKey, "copy": copyKey} {
		if _, err := callRoute(s, handle, map[string]string{"key": "a"}, map[string]any{"ttl": 5, "to": "b"}); !errors.Is(err, plugin.ErrForbidden) {
			t.Fatalf("%s on a read-only connection = %v, want forbidden", name, err)
		}
	}
	if m.Exists("b") || m.TTL("a") != 0 {
		t.Fatal("a read-only connection changed the keyspace")
	}
}

func TestReadOnlySessionBlocksEveryChangingRoute(t *testing.T) {
	s := &Session{opts: options{ReadOnly: true}}
	blocked := s.BlockedRoutes()
	for _, id := range []string{"redis.key.write", "redis.key.delete", "redis.key.expire", "redis.key.rename", "redis.key.copy", "redis.key.member.write", "redis.key.member.delete", "redis.client.kill"} {
		if blocked[id] == "" {
			t.Fatalf("%s is not blocked on a read-only connection: %v", id, blocked)
		}
	}
	for _, id := range []string{"redis.keys.list", "redis.key.read", "redis.terminal", "redis.monitor", "redis.memory.keys", "redis.pubsub.subscribe"} {
		if _, ok := blocked[id]; ok {
			t.Fatalf("%s must stay available on a read-only connection", id)
		}
	}
	if got := (&Session{}).BlockedRoutes(); len(got) != 0 {
		t.Fatalf("a writable connection blocks %v", got)
	}
}

func TestNaturalKeyOrder(t *testing.T) {
	keys := []string{"leaderboard:1317", "leaderboard:15988", "leaderboard:1060", "leaderboard:9", "a", "leaderboard:01", "leaderboard:1"}
	sort.SliceStable(keys, func(i, j int) bool { return naturalLess(keys[i], keys[j]) })
	want := []string{"a", "leaderboard:01", "leaderboard:1", "leaderboard:9", "leaderboard:1060", "leaderboard:1317", "leaderboard:15988"}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("natural order = %v, want %v", keys, want)
		}
	}
}
