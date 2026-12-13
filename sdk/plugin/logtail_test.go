package plugin

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func logRC(query string) *RequestContext {
	q, _ := url.ParseQuery(query)
	return NewRequestContext(context.Background(), User{}, nil, nil, q, nil)
}

func TestParseLogWindow(t *testing.T) {
	now := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		query string
		want  LogWindow
	}{
		{"", LogWindow{Tail: 200}},
		{"p.since=all&p.tail=all", LogWindow{}},
		{"p.since=15m&p.tail=50", LogWindow{Since: now.Add(-15 * time.Minute), Ago: 15 * time.Minute, Tail: 50}},
		{"p.since=2026-06-13T11:59:58.5Z", LogWindow{Since: time.Date(2026, 6, 13, 11, 59, 58, 5e8, time.UTC), Tail: 200}},
		{"p.since=1h&p.tail=0", LogWindow{Since: now.Add(-time.Hour), Ago: time.Hour}},
	}
	for _, tc := range cases {
		got, err := ParseLogWindow(logRC(tc.query), now, 200)
		if err != nil || !got.Since.Equal(tc.want.Since) || got.Ago != tc.want.Ago || got.Tail != tc.want.Tail {
			t.Errorf("%q = %+v, %v; want %+v", tc.query, got, err, tc.want)
		}
	}
	for _, query := range []string{"p.since=yesterday", "p.since=-5m", "p.tail=-1", "p.tail=10001", "p.tail=many"} {
		if _, err := ParseLogWindow(logRC(query), now, 200); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%q = %v, want invalid input", query, err)
		}
	}
}

func TestLogWindowIncludes(t *testing.T) {
	since := time.Unix(100, 0)
	w := LogWindow{Since: since}
	if !w.Includes(since) || !w.Includes(time.Time{}) || w.Includes(since.Add(-time.Nanosecond)) {
		t.Error("a window includes its own start and untimed lines, not earlier ones")
	}
}

// logClient collects what FollowLogs writes and ends after enough writes.
type logClient struct {
	mu     sync.Mutex
	out    bytes.Buffer
	ctx    context.Context
	cancel context.CancelFunc
}

func (c *logClient) Read([]byte) (int, error) { <-c.ctx.Done(); return 0, context.Canceled }
func (c *logClient) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(p)
}
func (c *logClient) Close() error             { c.cancel(); return nil }
func (c *logClient) Context() context.Context { return c.ctx }
func (c *logClient) lines() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Split(strings.TrimSpace(c.out.String()), "\n")
}

func TestFollowLogsTailsThenSendsOnlyNewLines(t *testing.T) {
	at := func(s int) time.Time { return time.Unix(1000+int64(s), 0).UTC() }
	batches := [][]LogLine{
		{{At: at(0), Text: "a"}, {At: at(1), Text: "b"}, {At: at(2), Text: "c"}, {At: at(2), Text: "d"}},
		{{At: at(2), Text: "c"}, {At: at(2), Text: "d"}, {At: at(2), Text: "e"}, {At: at(3), Text: "f"}},
		{{At: at(1), Text: "late"}, {At: at(3), Text: "f"}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	client := &logClient{ctx: ctx, cancel: cancel}
	var asked []time.Time
	fetch := func(_ context.Context, since time.Time) ([]LogLine, error) {
		asked = append(asked, since)
		if len(asked) > len(batches) {
			cancel()
			return nil, nil
		}
		return batches[len(asked)-1], nil
	}
	rc := NewRequestContext(context.Background(), User{}, nil, nil, nil, nil)
	if err := FollowLogs(rc, client, LogWindow{Since: at(0), Tail: 3}, time.Millisecond, fetch); err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, l := range client.lines() {
		texts = append(texts, l[strings.LastIndex(l, " ")+1:])
	}
	if got := strings.Join(texts, ","); got != "b,c,d,e,f" {
		t.Fatalf("sent %s, want the tail of 3 then only new lines", got)
	}
	if !asked[0].Equal(at(0)) || !asked[1].Equal(at(2)) || !asked[2].Equal(at(3)) {
		t.Errorf("cursor = %v", asked)
	}
}

func TestFollowLogsEndsWithTheFetchError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &logClient{ctx: ctx, cancel: cancel}
	rc := NewRequestContext(context.Background(), User{}, nil, nil, nil, nil)
	errQuota := errors.New("quota exhausted")
	err := FollowLogs(rc, client, LogWindow{}, time.Millisecond, func(context.Context, time.Time) ([]LogLine, error) {
		return nil, errQuota
	})
	if !errors.Is(err, errQuota) {
		t.Fatalf("FollowLogs = %v", err)
	}
}
