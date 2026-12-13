package dockerengine

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestComposeSourcesNameByServiceUnlessScaled(t *testing.T) {
	got := composeSources([]Row{
		{"id": "a", "name": "shop-web-1", "composeService": "web"},
		{"id": "b", "name": "shop-worker-1", "composeService": "worker"},
		{"id": "c", "name": "shop-worker-2", "composeService": "worker"},
	})
	want := map[string]string{"a": "web", "b": "shop-worker-1", "c": "shop-worker-2"}
	for id, name := range want {
		if got[id] != name {
			t.Fatalf("source of %s = %q, want %q", id, got[id], name)
		}
	}
}

func composeLogsDaemon(t *testing.T) *Session {
	t.Helper()
	backlog := map[string][]string{
		"w1": {"2026-01-01T00:00:01Z web one", "2026-01-01T00:00:03Z web three"},
		"d1": {"2026-01-01T00:00:02Z db two", "2026-01-01T00:00:04Z db four"},
	}
	// Each follow of a container serves its next batch; web stops after its
	// first batch and comes back with a line logged after the restart.
	follows := map[string][][]string{
		"w1": {
			{"2026-01-01T00:00:03Z web three", "2026-01-01T00:00:05Z web five"},
			{"2026-01-01T00:00:05Z web five", "2026-01-01T00:00:09Z web after restart"},
		},
		"d1": {{"2026-01-01T00:00:04Z db four", "2026-01-01T00:00:06Z db six"}},
	}
	var mu sync.Mutex
	served := map[string]int{}
	// Right after web's log ends the daemon still reports its previous
	// start, as a container mid-restart does.
	var webStopped time.Time
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := dockerAPIPath(r.URL.Path)
		switch {
		case p == "/_ping":
			w.Header().Set("Api-Version", "1.47")
			_, _ = io.WriteString(w, "OK")
		case p == "/containers/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `[
				{"Id":"w1","Names":["/shop-web-1"],"State":"running","Labels":{"com.docker.compose.project":"shop","com.docker.compose.service":"web"}},
				{"Id":"d1","Names":["/shop-db-1"],"State":"running","Labels":{"com.docker.compose.project":"shop","com.docker.compose.service":"db"}}]`)
		case strings.HasSuffix(p, "/json"):
			w.Header().Set("Content-Type", "application/json")
			mu.Lock()
			started := "2026-01-01T00:00:08Z"
			if strings.Contains(p, "/w1/") && time.Since(webStopped) < time.Second {
				started = "2026-01-01T00:00:01Z"
			}
			mu.Unlock()
			_, _ = io.WriteString(w, `{"Config":{"Tty":true},"State":{"Running":true,"StartedAt":"`+started+`"}}`)
		case strings.HasSuffix(p, "/logs"):
			id := strings.Split(p, "/")[2]
			if r.URL.Query().Get("follow") != "1" {
				_, _ = io.WriteString(w, strings.Join(backlog[id], "\n")+"\n")
				return
			}
			if r.URL.Query().Get("since") == "" {
				t.Errorf("follow for %s without since", id)
			}
			mu.Lock()
			n := served[id]
			served[id]++
			mu.Unlock()
			if n < len(follows[id]) {
				_, _ = io.WriteString(w, strings.Join(follows[id][n], "\n")+"\n")
				if id == "w1" && n == 0 {
					mu.Lock()
					webStopped = time.Now()
					mu.Unlock()
				}
				if n == len(follows[id])-1 {
					w.(http.Flusher).Flush()
					<-r.Context().Done()
				}
				return
			}
			<-r.Context().Done()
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

func TestComposeLogsMergeByTimeAndReattachARestartedService(t *testing.T) {
	s := composeLogsDaemon(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &logCapture{ctx: ctx}
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, map[string]string{"project": "shop"}, nil, nil)
	done := make(chan error, 1)
	go func() { done <- ComposeLogsStream(rc, client) }()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(client.String(), "after restart") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("ComposeLogsStream = %v", err)
	}
	var lines, notices []string
	for _, l := range strings.Split(strings.TrimSuffix(client.String(), "\n"), "\n") {
		if strings.HasPrefix(l, plugin.LogNoticeMark) {
			notices = append(notices, strings.TrimPrefix(l, plugin.LogNoticeMark))
		} else {
			lines = append(lines, l)
		}
	}
	want := []string{
		"[web] 2026-01-01T00:00:01Z web one",
		"[db] 2026-01-01T00:00:02Z db two",
		"[web] 2026-01-01T00:00:03Z web three",
		"[db] 2026-01-01T00:00:04Z db four",
	}
	if len(lines) < 4 || strings.Join(lines[:4], "\n") != strings.Join(want, "\n") {
		t.Fatalf("backlog not merged by time:\n%s", strings.Join(lines, "\n"))
	}
	seen := map[string]int{}
	for _, l := range lines {
		seen[l]++
	}
	for _, l := range []string{"[web] 2026-01-01T00:00:05Z web five", "[db] 2026-01-01T00:00:06Z db six", "[web] 2026-01-01T00:00:09Z web after restart"} {
		if seen[l] != 1 {
			t.Fatalf("%q seen %d times in:\n%s", l, seen[l], strings.Join(lines, "\n"))
		}
	}
	joined := strings.Join(notices, "\n")
	if !strings.Contains(joined, "web stopped") || !strings.Contains(joined, "web restarted, reattached at 00:00:08 UTC") || strings.Count(joined, "reattached") != 1 {
		t.Fatalf("notices = %q", notices)
	}
}
