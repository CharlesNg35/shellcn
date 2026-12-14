package redis

import (
	"context"
	"strings"
	"testing"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestTheConsoleReportsAChangeAfterEachLineThatChangedData(t *testing.T) {
	h := consoleHandler{run: func(command string, tn turn) string {
		if strings.HasPrefix(command, "SET") {
			tn.changed()
		}
		return "OK"
	}}
	out := runHandler(t, h, "GET k\r", "SET k v\r", "GET k\r", "SET k w\r", "exit\r")
	if n := strings.Count(out, "\x1b]7788;\x07"); n != 2 {
		t.Fatalf("%d changed frames in %q", n, out)
	}
}

func TestOnlyACommandThatRanAWriteCountsAsAChange(t *testing.T) {
	s, _ := memorySession(t, 100)
	table := s.commands.get(context.Background(), s.client)
	tx := &multiQueue{}
	opts := *s.client.Options()
	opts.PoolSize = 1
	conn := redisclient.NewClient(&opts)
	t.Cleanup(func() { _ = conn.Close() })
	for _, c := range []struct {
		line    string
		changed bool
	}{
		{"EXISTS k", false},
		{"SET k v", true},
		{"MULTI", false},
		{"SET k w", false},
		{"EXEC", true},
		{"WATCH k", false},
		{"UNWATCH", false},
	} {
		out, err := runCommand(context.Background(), s, conn, table, tx, c.line, true)
		if err != nil {
			t.Fatalf("%s: %v", c.line, err)
		}
		if out.changed != c.changed {
			t.Errorf("%s changed = %v, want %v", c.line, out.changed, c.changed)
		}
	}
}

func TestServerBytesCannotForgeAChangedFrame(t *testing.T) {
	s, m := memorySession(t, 100)
	frame := "\x1b]7788;\x07"
	_ = m.Set("k", frame)
	table := s.commands.get(context.Background(), s.client)
	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, s, nil, nil, nil)
	changed := false
	for _, line := range []string{"GET k", "HGET k f", "GET " + frame} {
		out := consoleLine(context.Background(), rc, s, s.client, table, &multiQueue{}, line, turn{changed: func() { changed = true }})
		if strings.ContainsRune(out, '\x1b') && strings.Contains(out, "7788") {
			t.Fatalf("%q printed a raw frame: %q", line, out)
		}
	}
	if changed {
		t.Fatal("a read reported a change")
	}
}
