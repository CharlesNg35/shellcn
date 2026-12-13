package redis

import (
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func saveWith(s *Session, key string, body map[string]any) error {
	_, err := callRoute(s, writeKey, map[string]string{"key": key}, body)
	return err
}

func TestSaveRefusesToOverwriteAConcurrentChange(t *testing.T) {
	s, m := memorySession(t, 100)
	_ = m.Set("greeting", "hello")
	loaded := readDetail(t, s, map[string]string{"key": "greeting"})

	_ = m.Set("greeting", "changed elsewhere")
	err := saveWith(s, "greeting", map[string]any{"type": "string", "value": "mine", "original": map[string]any{"type": loaded.Type, "value": loaded.Value}})
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("save over a concurrent change = %v, want conflict", err)
	}
	if v, _ := m.Get("greeting"); v != "changed elsewhere" {
		t.Fatalf("the concurrent change was overwritten: %q", v)
	}

	err = saveWith(s, "greeting", map[string]any{"type": "string", "value": "mine", "original": map[string]any{"type": loaded.Type, "value": loaded.Value}, "force": true})
	if err != nil {
		t.Fatalf("forced save: %v", err)
	}
	if v, _ := m.Get("greeting"); v != "mine" {
		t.Fatalf("forced save wrote %q", v)
	}
}

func TestSaveGoesThroughWhileTheValueIsUnchanged(t *testing.T) {
	s, m := memorySession(t, 100)
	m.HSet("user:1", "name", "Ada", "age", "36")
	_, _ = m.ZAdd("board", 1.5, "a")
	_, _ = m.ZAdd("board", 2, "b")

	for key, next := range map[string]map[string]any{
		"user:1": {"type": "hash", "value": `{"name":"Ada","age":"37"}`},
		"board":  {"type": "zset", "value": `[{"member":"a","score":3}]`},
	} {
		loaded := readDetail(t, s, map[string]string{"key": key})
		next["original"] = map[string]any{"type": loaded.Type, "value": loaded.Value}
		if err := saveWith(s, key, next); err != nil {
			t.Fatalf("save of unchanged %s: %v", key, err)
		}
	}
	if v := m.HGet("user:1", "age"); v != "37" {
		t.Fatalf("hash save wrote age=%q", v)
	}
}

func TestSaveConflictsWhenTheKeyWasDeletedOrRetyped(t *testing.T) {
	s, m := memorySession(t, 100)
	_ = m.Set("k", "v")
	loaded := readDetail(t, s, map[string]string{"key": "k"})
	original := map[string]any{"type": loaded.Type, "value": loaded.Value}

	m.Del("k")
	if err := saveWith(s, "k", map[string]any{"type": "string", "value": "x", "original": original}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("save of a deleted key = %v, want conflict", err)
	}
	if m.Exists("k") {
		t.Fatal("a refused save recreated the key")
	}
	_, _ = m.Push("k", "item")
	if err := saveWith(s, "k", map[string]any{"type": "string", "value": "x", "original": original}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("save of a retyped key = %v, want conflict", err)
	}
}

func TestBinaryValuesCompareInTheirWireForm(t *testing.T) {
	s, m := memorySession(t, 100)
	_ = m.Set("bin", "\xff\x00raw")
	loaded := readDetail(t, s, map[string]string{"key": "bin"})
	err := saveWith(s, "bin", map[string]any{"type": "string", "value": "text", "original": map[string]any{"type": loaded.Type, "value": loaded.Value}})
	if err != nil {
		t.Fatalf("save over an unchanged binary value: %v", err)
	}
}
