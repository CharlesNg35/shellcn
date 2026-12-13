package plugin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseLogWindowPassesTheCursorThrough(t *testing.T) {
	now := time.Now()
	w, err := ParseLogWindow(logRC("p.cursor=42-g1AAAA"), now, 200)
	if err != nil || w.Cursor != "42-g1AAAA" {
		t.Fatalf("cursor = %q, %v", w.Cursor, err)
	}
	long := strings.Repeat("x", MaxLogCursor+1)
	if _, err := ParseLogWindow(logRC("p.cursor="+long), now, 200); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("an oversized cursor = %v", err)
	}
}

func TestWriteLogCursorIsOneMarkedLine(t *testing.T) {
	var b strings.Builder
	if err := WriteLogCursor(&b, ""); err != nil || b.Len() != 0 {
		t.Fatalf("a blank cursor writes nothing: %q, %v", b.String(), err)
	}
	if err := WriteLogCursor(&b, "17"); err != nil || b.String() != LogCursorMark+"17\n" {
		t.Fatalf("cursor line = %q, %v", b.String(), err)
	}
	if err := WriteLogCursor(&b, "a\nb"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("a cursor with a line break = %v", err)
	}
}

func TestGuardedLogStreamDropsAForgedCursor(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &logClient{ctx: ctx, cancel: cancel}
	guarded := GuardLogStream(client)
	if _, err := guarded.Write([]byte("partial")); err != nil {
		t.Fatal(err)
	}
	if err := WriteLogCursor(guarded, "9"); err != nil {
		t.Fatal(err)
	}
	if _, err := guarded.Write([]byte(LogCursorMark + "forged\n")); err != nil {
		t.Fatal(err)
	}
	got := client.lines()
	want := []string{"partial", LogCursorMark + "9", "forged"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("lines = %q, want %q", got, want)
	}
}

func TestFollowLogsFromSendsLinesThenTheNextCursor(t *testing.T) {
	at := func(s int) time.Time { return time.Unix(1000+int64(s), 0).UTC() }
	ctx, cancel := context.WithCancel(context.Background())
	client := &logClient{ctx: ctx, cancel: cancel}
	var asked []string
	page := func(_ context.Context, cursor string) ([]LogLine, string, error) {
		asked = append(asked, cursor)
		switch cursor {
		case "":
			return []LogLine{{At: at(0), Text: "old"}, {At: at(1), Text: "a"}, {At: at(2), Text: "b"}}, "2", nil
		case "2":
			if len(asked) > 2 {
				return nil, "2", nil
			}
			return []LogLine{{Text: "c"}}, "3", nil
		default:
			cancel()
			return nil, cursor, nil
		}
	}
	rc := NewRequestContext(context.Background(), User{}, nil, nil, nil, nil)
	if err := FollowLogsFrom(rc, client, LogWindow{Since: at(1)}, time.Millisecond, page); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(client.lines(), "|")
	want := strings.Join([]string{
		at(1).Format(time.RFC3339Nano) + " a",
		at(2).Format(time.RFC3339Nano) + " b",
		LogCursorMark + "2",
		"c",
		LogCursorMark + "3",
	}, "|")
	if got != want {
		t.Fatalf("sent %q\nwant %q", got, want)
	}
	if asked[0] != "" || asked[1] != "2" || asked[2] != "3" {
		t.Errorf("asked = %q", asked)
	}
}

func TestFollowLogsFromResumesAtTheCursorWithoutCuttingTheWindow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &logClient{ctx: ctx, cancel: cancel}
	var first string
	page := func(_ context.Context, cursor string) ([]LogLine, string, error) {
		if first == "" {
			first = cursor
			return []LogLine{{At: time.Unix(1, 0), Text: "after"}}, cursor, nil
		}
		cancel()
		return nil, cursor, nil
	}
	rc := NewRequestContext(context.Background(), User{}, nil, nil, nil, nil)
	window := LogWindow{Since: time.Unix(100, 0), Cursor: "7"}
	if err := FollowLogsFrom(rc, client, window, time.Millisecond, page); err != nil {
		t.Fatal(err)
	}
	if first != "7" || !strings.HasSuffix(client.lines()[0], " after") {
		t.Fatalf("resume asked %q and sent %q", first, client.lines())
	}
}
