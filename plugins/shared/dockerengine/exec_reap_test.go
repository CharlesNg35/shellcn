package dockerengine

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	dockerclient "github.com/moby/moby/client"
)

type reapDaemon struct {
	mu      sync.Mutex
	running bool
	created [][]any
	started []string
}

func newReapClient(t *testing.T, d *reapDaemon) *dockerclient.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		p := dockerAPIPath(r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case p == "/_ping":
			w.Header().Set("Api-Version", "1.54")
		case p == "/exec/shell/json":
			_ = json.NewEncoder(w).Encode(map[string]any{"ID": "shell", "Running": d.running})
		case r.Method == http.MethodPost && p == "/containers/c1/exec":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cmd, _ := body["Cmd"].([]any)
			d.created = append(d.created, cmd)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "reaper"})
		case r.Method == http.MethodPost && strings.HasSuffix(p, "/start"):
			d.started = append(d.started, p)
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	cli, err := dockerclient.New(
		dockerclient.WithHost("http://docker"),
		dockerclient.WithDialContext(func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", u.Host)
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return cli
}

func TestClosingAShellHangsUpItsStillRunningProcesses(t *testing.T) {
	d := &reapDaemon{running: true}
	reapExec(newReapClient(t, d), "c1", "shell", "m1")
	if len(d.created) != 1 || len(d.started) != 1 || d.started[0] != "/exec/reaper/start" {
		t.Fatalf("want one reaper exec started, got created=%v started=%v", d.created, d.started)
	}
	cmd := d.created[0]
	if len(cmd) != 5 || cmd[0] != "sh" || cmd[4] != "m1" || !strings.Contains(cmd[2].(string), "kill") {
		t.Fatalf("reaper must signal the marked processes, got %v", cmd)
	}
}

func TestClosingAShellThatAlreadyExitedStartsNothing(t *testing.T) {
	d := &reapDaemon{}
	reapExec(newReapClient(t, d), "c1", "shell", "m1")
	if len(d.created) != 0 {
		t.Fatalf("no reaper for an exited exec, got %v", d.created)
	}
}

func TestTerminalExecsCarryTheirMarker(t *testing.T) {
	a, b := newExecMarker(), newExecMarker()
	if len(a) != 32 || a == b {
		t.Fatalf("markers must be unique 128-bit hex, got %q %q", a, b)
	}
}
