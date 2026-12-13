package dockerengine

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// followedLogsDaemon serves a container whose multiplexed log stream never ends.
func followedLogsDaemon(t *testing.T) *Session {
	t.Helper()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.47")
			_, _ = io.WriteString(w, "OK")
		case strings.HasSuffix(r.URL.Path, "/containers/app/json"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"Id":"app","Config":{"Tty":false}}`)
		case strings.HasSuffix(r.URL.Path, "/containers/app/logs"):
			w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
			flusher, _ := w.(http.Flusher)
			for i := 0; ; i++ {
				payload := []byte("2026-01-01T00:00:00.000000000Z tick\n")
				header := make([]byte, 8)
				header[0] = byte(1 + i%2)
				binary.BigEndian.PutUint32(header[4:], uint32(len(payload)))
				if _, err := w.Write(append(header, payload...)); err != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
				select {
				case <-r.Context().Done():
					return
				case <-time.After(2 * time.Millisecond):
				}
			}
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	cli, err := dockerclient.New(
		dockerclient.WithHost("http://docker"),
		dockerclient.WithDialContext(func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", u.Host)
		}),
	)
	if err != nil {
		t.Fatalf("docker client: %v", err)
	}
	s := &Session{cli: cli}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

type logCapture struct {
	ctx context.Context
	mu  sync.Mutex
	out strings.Builder
}

func (c *logCapture) Read([]byte) (int, error) { <-c.ctx.Done(); return 0, io.EOF }
func (c *logCapture) Close() error             { return nil }
func (c *logCapture) Context() context.Context { return c.ctx }
func (c *logCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(p)
}

func (c *logCapture) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.String()
}

func TestLogsStreamStopsWhenClientLeaves(t *testing.T) {
	s := followedLogsDaemon(t)
	time.Sleep(20 * time.Millisecond)
	baseline := runtime.NumGoroutine()
	for range 3 {
		ctx, cancel := context.WithCancel(context.Background())
		client := &logCapture{ctx: ctx}
		rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, map[string]string{"id": "app", "since": "15m", "tail": "all"}, nil, nil)
		done := make(chan error, 1)
		go func() { done <- LogsStream(rc, client) }()
		deadline := time.Now().Add(2 * time.Second)
		for !strings.Contains(client.String(), "tick") && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if !strings.Contains(client.String(), "Z tick\n") {
			t.Fatalf("no demuxed log lines: %q", client.String())
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("LogsStream = %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("LogsStream still running after the client left")
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > baseline+2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > baseline+2 {
		t.Fatalf("goroutines %d after 3 followed log streams ended, baseline %d", n, baseline)
	}
}
