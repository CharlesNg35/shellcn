package kubernetes

import (
	"context"
	"errors"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestCopyPrefixedLogTruncatesOverlongLineAndContinues(t *testing.T) {
	long := strings.Repeat("x", maxLogLineBytes+300*1024)
	src := strings.NewReader("first\n" + long + "\nafter\nno newline at end")
	var out strings.Builder
	write := func(b []byte) (int, error) { return out.Write(b) }
	if err := copyPrefixedLog(context.Background(), write, src, "[app] "); err != nil {
		t.Fatalf("copy: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4", len(lines))
	}
	if lines[0] != "[app] first" || lines[2] != "[app] after" || lines[3] != "[app] no newline at end" {
		t.Fatalf("unexpected lines %q / %q / %q", lines[0], lines[2], lines[3])
	}
	wantLong := "[app] " + strings.Repeat("x", maxLogLineBytes) + " … [truncated 307200 bytes]"
	if lines[1] != wantLong {
		t.Fatalf("long line has %d bytes, suffix %q", len(lines[1]), lines[1][len(lines[1])-40:])
	}
}

type failAfter struct {
	r   io.Reader
	err error
}

func (f *failAfter) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if errors.Is(err, io.EOF) {
		return n, f.err
	}
	return n, err
}

func TestCopyPrefixedLogDeliversThePartialLineWhenTheStreamBreaks(t *testing.T) {
	src := &failAfter{r: strings.NewReader("whole\nhalf a li"), err: io.ErrUnexpectedEOF}
	var out strings.Builder
	write := func(b []byte) (int, error) { return out.Write(b) }
	err := copyPrefixedLog(context.Background(), write, src, "[app] ")
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v, want the read error", err)
	}
	if got, want := out.String(), "[app] whole\n[app] half a li\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestPodLogOptionsSinceAndTail(t *testing.T) {
	cases := []struct {
		params      map[string]string
		sinceSecs   int64
		sinceTime   string
		tail        int64
		wantInvalid bool
	}{
		{params: map[string]string{"since": "15m", "tail": "100"}, sinceSecs: 900, tail: 100},
		{params: map[string]string{"since": "1h30m"}, sinceSecs: 5400},
		{params: map[string]string{"since": "2026-06-13T12:00:00Z", "tail": "all"}, sinceTime: "2026-06-13T12:00:00Z"},
		{params: map[string]string{"since": "yesterday"}, wantInvalid: true},
	}
	for _, tc := range cases {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, nil, tc.params, nil, nil)
		opts, err := podLogOptions(rc)
		if tc.wantInvalid {
			if !errors.Is(err, plugin.ErrInvalidInput) {
				t.Fatalf("%v: err = %v, want invalid input", tc.params, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%v: %v", tc.params, err)
		}
		if tc.sinceSecs != 0 && (opts.SinceSeconds == nil || *opts.SinceSeconds != tc.sinceSecs) {
			t.Fatalf("%v: SinceSeconds = %v, want %d", tc.params, opts.SinceSeconds, tc.sinceSecs)
		}
		if tc.sinceTime != "" && (opts.SinceTime == nil || opts.SinceTime.UTC().Format(time.RFC3339) != tc.sinceTime) {
			t.Fatalf("%v: SinceTime = %v, want %s", tc.params, opts.SinceTime, tc.sinceTime)
		}
		if tc.tail == 0 && opts.TailLines != nil {
			t.Fatalf("%v: TailLines = %d, want unset", tc.params, *opts.TailLines)
		}
		if tc.tail != 0 && (opts.TailLines == nil || *opts.TailLines != tc.tail) {
			t.Fatalf("%v: TailLines = %v, want %d", tc.params, opts.TailLines, tc.tail)
		}
	}
}

func TestLogsStreamStopsWhenClientLeaves(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/default/pods/web-1", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{
			"apiVersion": "v1", "kind": "Pod",
			"metadata": obj{"name": "web-1", "namespace": "default"},
			"spec":     obj{"containers": []obj{{"name": "app"}, {"name": "sidecar"}}},
		})
	})
	followed := func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		for {
			if _, err := io.WriteString(w, "tick\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	mux.HandleFunc("/api/v1/namespaces/default/pods/web-1/log", followed)
	sess := connectTo(t, mux)

	for _, container := range []string{"app", ""} {
		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithCancel(context.Background())
		cc := &captureClient{ctx: ctx}
		rcx := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, sess,
			map[string]string{"namespace": "default", "name": "web-1", "container": container}, nil, nil)
		done := make(chan error, 1)
		go func() { done <- LogsStream(rcx, cc) }()
		deadline := time.Now().Add(2 * time.Second)
		for !strings.Contains(cc.snapshot(), "tick") && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("container %q: LogsStream = %v", container, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("container %q: LogsStream still running after the client left", container)
		}
		deadline = time.Now().Add(3 * time.Second)
		for runtime.NumGoroutine() > baseline+2 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if n := runtime.NumGoroutine(); n > baseline+2 {
			t.Fatalf("container %q: goroutines %d after stream end, baseline %d", container, n, baseline)
		}
	}
}

func (c *captureClient) snapshot() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.String()
}
