package redis

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func memorySession(t *testing.T, valueLimit int) (*Session, *miniredis.Miniredis) {
	t.Helper()
	m := miniredis.RunT(t)
	client := redisclient.NewClient(&redisclient.Options{Addr: m.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return &Session{client: client, opts: options{ValueLimit: valueLimit, Timeout: 5 * time.Second}}, m
}

func callRoute(s *Session, handle plugin.Handler, params map[string]string, body any) (any, error) {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	return handle(plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, s, params, nil, raw))
}

func readDetail(t *testing.T, s *Session, params map[string]string) keyDetail {
	t.Helper()
	out, err := callRoute(s, readKey, params, nil)
	if err != nil {
		t.Fatalf("read %v: %v", params, err)
	}
	return out.(keyDetail)
}

func TestKeyRoutesUseTheKeyVerbatim(t *testing.T) {
	s, m := memorySession(t, 100)
	_ = m.Set(" padded ", "spaced")
	_ = m.Set("padded", "plain")

	if got := readDetail(t, s, map[string]string{"key": " padded "}); got.Value != "spaced" {
		t.Fatalf("read of %q returned %#v", " padded ", got.Value)
	}
	if _, err := callRoute(s, writeKey, map[string]string{"key": " padded "}, map[string]any{"type": "string", "value": "edited"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := callRoute(s, deleteKey, map[string]string{"key": " padded "}, nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if m.Exists(" padded ") {
		t.Fatal("the padded key must be deleted")
	}
	if got, _ := m.Get("padded"); got != "plain" {
		t.Fatalf("a different key was touched: padded = %q", got)
	}
}

func TestCollectionWritesRejectInvalidJSON(t *testing.T) {
	s, m := memorySession(t, 100)
	m.HSet("h", "a", "1")
	_, _ = m.Push("l", "x")

	for _, tc := range []struct {
		key, kind, value string
	}{
		{"h", "hash", "a=2\nb=3"},
		{"h", "hash", `{"a": 1,}`},
		{"l", "list", "y\nz"},
	} {
		_, err := callRoute(s, writeKey, map[string]string{"key": tc.key}, map[string]any{"type": tc.kind, "value": tc.value})
		if !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("%s %q: err = %v, want invalid input", tc.kind, tc.value, err)
		}
	}
	if got := m.HGet("h", "a"); got != "1" {
		t.Fatalf("hash changed after a rejected write: a = %q", got)
	}
	if got, _ := m.List("l"); len(got) != 1 || got[0] != "x" {
		t.Fatalf("list changed after a rejected write: %v", got)
	}
}

func TestTruncatedCollectionIsReadOnlyAndCannotBeReplaced(t *testing.T) {
	s, m := memorySession(t, 3)
	for _, f := range []string{"a", "b", "c", "d", "e"} {
		m.HSet("h", f, "v")
	}

	detail := readDetail(t, s, map[string]string{"key": "h"})
	if !detail.Truncated || detail.ReadOnly == "" {
		t.Fatalf("a hash over the value limit must be truncated and read-only: %#v", detail)
	}
	_, err := callRoute(s, writeKey, map[string]string{"key": "h"}, map[string]any{"type": "hash", "value": `{"a":"changed"}`})
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("replacing a truncated hash: err = %v, want conflict", err)
	}
	if keys, _ := m.HKeys("h"); len(keys) != 5 {
		t.Fatalf("hash lost fields: %v", keys)
	}
}

func TestLargeStringsAreCappedAndNotReplaceable(t *testing.T) {
	restore := stringReadLimit
	stringReadLimit = 16
	t.Cleanup(func() { stringReadLimit = restore })
	s, m := memorySession(t, 100)
	_ = m.Set("big", strings.Repeat("x", 40))

	detail := readDetail(t, s, map[string]string{"key": "big"})
	if detail.Value != strings.Repeat("x", 16) || !detail.Truncated || detail.ReadOnly == "" || detail.Size != 40 {
		t.Fatalf("a string over the read cap must come back capped and read-only: %#v", detail)
	}
	_, err := callRoute(s, writeKey, map[string]string{"key": "big"}, map[string]any{"type": "string", "value": "short"})
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("replacing a capped string: err = %v, want conflict", err)
	}
	if got, _ := m.Get("big"); len(got) != 40 {
		t.Fatalf("capped string was overwritten: %d bytes", len(got))
	}
}

func TestCappedStringNeverSplitsACharacter(t *testing.T) {
	restore := stringReadLimit
	stringReadLimit = 4
	t.Cleanup(func() { stringReadLimit = restore })
	s, m := memorySession(t, 100)
	_ = m.Set("utf", "aéééé")

	detail := readDetail(t, s, map[string]string{"key": "utf"})
	if detail.Value != "aé" || detail.ValueEncoding != "" {
		t.Fatalf("capped text must end on a character boundary: %#v", detail)
	}
}

func TestBinaryStringsRoundTripAsBase64(t *testing.T) {
	s, m := memorySession(t, 100)
	raw := "\xff\x00\xfebin"
	_ = m.Set("bin", raw)

	detail := readDetail(t, s, map[string]string{"key": "bin"})
	if detail.ValueEncoding != "base64" || detail.Value != base64.StdEncoding.EncodeToString([]byte(raw)) {
		t.Fatalf("binary value must be base64 encoded: %#v", detail)
	}
	next := "\x01\x02\xff"
	if _, err := callRoute(s, writeKey, map[string]string{"key": "bin"}, map[string]any{"type": "string", "encoding": "base64", "value": base64.StdEncoding.EncodeToString([]byte(next))}); err != nil {
		t.Fatalf("write base64: %v", err)
	}
	if got, _ := m.Get("bin"); got != next {
		t.Fatalf("binary write = %q, want %q", got, next)
	}
}

func TestBinaryKeysAreListedAndAddressable(t *testing.T) {
	s, m := memorySession(t, 100)
	key := "\xffkey"
	_ = m.Set(key, "value")
	encoded := base64.StdEncoding.EncodeToString([]byte(key))

	out, err := callRoute(s, listKeys, nil, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	items := out.(plugin.Page[keyEntry]).Items
	if len(items) != 1 || items[0].Key != encoded || items[0].KeyEncoding != "base64" || items[0].Label != `\xffkey` {
		t.Fatalf("binary key entry = %#v", items)
	}
	params := map[string]string{"key": encoded, "keyEncoding": "base64"}
	if got := readDetail(t, s, params); got.Value != "value" || got.Key != encoded {
		t.Fatalf("read binary key = %#v", got)
	}
	if _, err := callRoute(s, deleteKey, params, nil); err != nil {
		t.Fatalf("delete binary key: %v", err)
	}
	if m.Exists(key) {
		t.Fatal("binary key must be deleted")
	}
}

func TestBinaryCollectionMembersAreReadOnly(t *testing.T) {
	s, m := memorySession(t, 100)
	m.HSet("h", "field", "\xff\xfe")

	detail := readDetail(t, s, map[string]string{"key": "h"})
	if detail.ReadOnly == "" {
		t.Fatalf("a hash holding binary data must be read-only: %#v", detail)
	}
}

func TestWritesKeepTheTTLOnEveryServerVersion(t *testing.T) {
	for name, command := range map[string]string{
		"redis 7 and later": expireTimeCommand,
		"before redis 7":    "NO-SUCH-COMMAND",
	} {
		t.Run(name, func(t *testing.T) {
			prev := expireTimeCommand
			expireTimeCommand = command
			t.Cleanup(func() { expireTimeCommand = prev })
			s, m := memorySession(t, 100)
			m.SetTime(time.UnixMilli(time.Now().UnixMilli()))
			_ = m.Set("s", "v")
			m.SetTTL("s", 90500*time.Millisecond)
			m.HSet("h", "a", "1")
			m.SetTTL("h", 90500*time.Millisecond)
			_ = m.Set("plain", "v")

			for key, body := range map[string]map[string]any{
				"s":     {"type": "string", "value": "w"},
				"h":     {"type": "hash", "value": `{"b":"2"}`},
				"plain": {"type": "string", "value": "w"},
			} {
				if _, err := callRoute(s, writeKey, map[string]string{"key": key}, body); err != nil {
					t.Fatalf("write %s: %v", key, err)
				}
			}
			for _, key := range []string{"s", "h"} {
				if got := m.TTL(key); got != 90500*time.Millisecond {
					t.Fatalf("%s TTL = %v, want 90.5s kept", key, got)
				}
			}
			if got := m.TTL("plain"); got != 0 {
				t.Fatalf("a key without a TTL gained one: %v", got)
			}
			if got, _ := m.Get("s"); got != "w" {
				t.Fatalf("string not replaced: %q", got)
			}
			if got := m.HGet("h", "b"); got != "2" || m.HGet("h", "a") != "" {
				t.Fatalf("hash not replaced: b=%q a=%q", m.HGet("h", "b"), m.HGet("h", "a"))
			}
		})
	}
}

func TestWriteFailsWhenTheKeyChangesUnderneath(t *testing.T) {
	s, m := memorySession(t, 100)
	m.HSet("h", "a", "1")
	beforeWriteCommit = func() { m.HSet("h", "other", "x") }
	t.Cleanup(func() { beforeWriteCommit = nil })

	_, err := callRoute(s, writeKey, map[string]string{"key": "h"}, map[string]any{"type": "hash", "value": `{"a":"2"}`})
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("concurrent change: err = %v, want conflict", err)
	}
	if got := m.HGet("h", "other"); got != "x" {
		t.Fatalf("concurrent field lost: %q", got)
	}
}
