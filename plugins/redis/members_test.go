package redis

import (
	"encoding/base64"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func pageAll(t *testing.T, s *Session, key, match string) []memberItem {
	t.Helper()
	var out []memberItem
	cursor := ""
	for range 1000 {
		res, err := callRoute(s, listMembers, map[string]string{"key": key, "cursor": cursor, "count": "7", "match": match}, nil)
		if err != nil {
			t.Fatal(err)
		}
		page := res.(memberPage)
		out = append(out, page.Items...)
		if page.Cursor == "" {
			return out
		}
		cursor = page.Cursor
	}
	t.Fatal("paging never finished")
	return nil
}

func TestMembersPageThroughEveryCollectionType(t *testing.T) {
	s, m := memorySession(t, 10)
	for i := range 25 {
		m.HSet("h", fmt.Sprintf("f%02d", i), fmt.Sprint(i))
		_, _ = m.SetAdd("s", fmt.Sprintf("m%02d", i))
		_, _ = m.ZAdd("z", float64(i), fmt.Sprintf("z%02d", i))
		_, _ = m.Push("l", fmt.Sprintf("v%02d", i))
	}
	for _, key := range []string{"h", "s", "z", "l"} {
		items := pageAll(t, s, key, "")
		seen := map[string]bool{}
		for _, it := range items {
			seen[it.Member] = true
		}
		if len(seen) != 25 {
			t.Fatalf("%s: paged %d distinct members, want 25", key, len(seen))
		}
	}
	list := pageAll(t, s, "l", "")
	if list[3].Index == nil || *list[3].Index != 3 || list[3].Member != "v03" {
		t.Fatalf("list items keep their position: %+v", list[3])
	}
	zs := pageAll(t, s, "z", "")
	if zs[0].Member != "z00" || zs[0].Score == nil || *zs[0].Score != 0 {
		t.Fatalf("sorted sets page in score order: %+v", zs[0])
	}
	if got := pageAll(t, s, "h", "f1*"); len(got) != 10 {
		t.Fatalf("match narrowed the hash to %d fields, want 10", len(got))
	}
}

func writeMember(s *Session, key string, body map[string]any) error {
	_, err := callRoute(s, writeMemberRoute, map[string]string{"key": key}, body)
	return err
}

func deleteMember(s *Session, key string, body map[string]any) error {
	_, err := callRoute(s, deleteMemberRoute, map[string]string{"key": key}, body)
	return err
}

func TestMemberEditsChangeOnlyThatMemberAndKeepTheTTL(t *testing.T) {
	s, m := memorySession(t, 10)
	s.opts.ReadOnly = false
	for i := range 50 {
		m.HSet("h", fmt.Sprintf("f%02d", i), "v")
	}
	m.SetTTL("h", time.Hour)

	if err := writeMember(s, "h", map[string]any{"type": "hash", "member": "f01", "previous": "f01", "value": "edited"}); err != nil {
		t.Fatal(err)
	}
	if err := writeMember(s, "h", map[string]any{"type": "hash", "member": "renamed", "previous": "f02", "value": "v2"}); err != nil {
		t.Fatal(err)
	}
	if err := deleteMember(s, "h", map[string]any{"type": "hash", "member": "f03"}); err != nil {
		t.Fatal(err)
	}
	if m.HGet("h", "f01") != "edited" || m.HGet("h", "renamed") != "v2" || m.HGet("h", "f02") != "" || m.HGet("h", "f03") != "" {
		t.Fatal("member edits were not applied exactly")
	}
	if keys, _ := m.HKeys("h"); len(keys) != 49 {
		t.Fatalf("hash has %d fields, want 49", len(keys))
	}
	if m.TTL("h") != time.Hour {
		t.Fatalf("TTL = %v, member edits must keep it", m.TTL("h"))
	}
	err := writeMember(s, "h", map[string]any{"type": "hash", "member": "f04", "previous": "f05", "value": "x"})
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("renaming onto an existing field must conflict, got %v", err)
	}
}

func TestSetAndSortedSetMembers(t *testing.T) {
	s, m := memorySession(t, 10)
	s.opts.ReadOnly = false
	_, _ = m.SetAdd("s", "a", "b")
	_, _ = m.ZAdd("z", 1, "a")

	if err := writeMember(s, "s", map[string]any{"type": "set", "member": "c", "previous": "a"}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := m.IsMember("s", "a"); ok {
		t.Fatal("the renamed member is gone")
	}
	if ok, _ := m.IsMember("s", "c"); !ok {
		t.Fatal("the new member is there")
	}
	if err := writeMember(s, "z", map[string]any{"type": "zset", "member": "a", "previous": "a", "score": 7.5}); err != nil {
		t.Fatal(err)
	}
	if score, _ := m.ZScore("z", "a"); score != 7.5 {
		t.Fatalf("score = %v", score)
	}
	if err := deleteMember(s, "s", map[string]any{"type": "set", "member": "b"}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := m.IsMember("s", "b"); ok {
		t.Fatal("deleted member still there")
	}
}

func TestListEditsCheckTheItemHasNotMoved(t *testing.T) {
	s, m := memorySession(t, 10)
	s.opts.ReadOnly = false
	_, _ = m.Push("l", "a", "b", "b", "c")

	if err := writeMember(s, "l", map[string]any{"type": "list", "index": 1, "previous": "b", "member": "B"}); err != nil {
		t.Fatal(err)
	}
	err := writeMember(s, "l", map[string]any{"type": "list", "index": 0, "previous": "stale", "member": "x"})
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("a moved item must conflict, got %v", err)
	}
	if err := deleteMember(s, "l", map[string]any{"type": "list", "index": 2, "member": "b"}); err != nil {
		t.Fatal(err)
	}
	if err := writeMember(s, "l", map[string]any{"type": "list", "member": "d"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.List("l"); fmt.Sprint(got) != "[a B c d]" {
		t.Fatalf("list = %v, want [a B c d]", got)
	}
}

func TestBinaryMembersRoundTrip(t *testing.T) {
	s, m := memorySession(t, 10)
	s.opts.ReadOnly = false
	raw := "\xff\x00bin"
	m.HSet("h", raw, "\xfe\x02")
	items := pageAll(t, s, "h", "")
	if items[0].MemberEncoding != base64Encoding || items[0].ValueEncoding != base64Encoding {
		t.Fatalf("binary member and value must travel as base64: %+v", items[0])
	}
	b64 := base64.StdEncoding.EncodeToString
	err := writeMember(s, "h", map[string]any{
		"type": "hash", "member": b64([]byte(raw)), "memberEncoding": base64Encoding,
		"previous": b64([]byte(raw)), "previousEncoding": base64Encoding,
		"value": b64([]byte("\x03")), "valueEncoding": base64Encoding,
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.HGet("h", raw) != "\x03" {
		t.Fatalf("binary value = %q", m.HGet("h", raw))
	}
}

func TestMemberWritesRespectReadOnlyAndType(t *testing.T) {
	s, m := memorySession(t, 10)
	s.opts.ReadOnly = true
	m.HSet("h", "a", "1")
	if err := writeMember(s, "h", map[string]any{"type": "hash", "member": "a", "value": "2"}); err == nil {
		t.Fatal("read-only mode must refuse member writes")
	}
	s.opts.ReadOnly = false
	if err := writeMember(s, "h", map[string]any{"type": "set", "member": "a"}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("a type mismatch must conflict, got %v", err)
	}
	if err := writeMember(s, "missing", map[string]any{"type": "hash", "member": "a", "value": "1"}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("a missing key must not be created by a member write, got %v", err)
	}
}

func TestAMatchScansOnUntilItFindsSomething(t *testing.T) {
	s, m := memorySession(t, 10)
	for i := range 600 {
		m.HSet("h", fmt.Sprintf("f%03d", i), "v")
	}
	res, err := callRoute(s, listMembers, map[string]string{"key": "h", "count": "7", "match": "f599"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if page := res.(memberPage); len(page.Items) != 1 || page.Items[0].Member != "f599" {
		t.Fatalf("one request must reach the match, got %+v", page)
	}
}
