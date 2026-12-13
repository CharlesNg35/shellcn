package servermonitor

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/charlesng35/shellcn/plugins/shared/hostmonitor"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// TestMain doubles as a long-running, multi-threaded helper process for the
// signal and renice tests.
func TestMain(m *testing.M) {
	if os.Getenv("SERVERMONITOR_HELPER") == "1" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func startHelper(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "SERVERMONITOR_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd
}

// agentSession connects the plugin to a real host-monitor agent API.
func agentSession(t *testing.T, opts hostmonitor.Options) plugin.Session {
	t.Helper()
	srv := httptest.NewServer(hostmonitor.Handler(hostmonitor.NewLocal(opts)))
	t.Cleanup(srv.Close)
	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Transport: plugin.TransportAgent,
		Config:    map[string]any{"metrics_interval_seconds": 1},
		Net:       fakeHostMonitorNet{baseURL: srv.URL},
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}

func call(sess plugin.Session, h plugin.Handler, params map[string]string, query url.Values, body string) (any, error) {
	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, sess, params, query, []byte(body))
	return h(rc)
}

// startedAt is the start time the process list reports for pid.
func startedAt(t *testing.T, pid int) string {
	t.Helper()
	p, err := process.NewProcess(int32(pid))
	if err != nil {
		t.Fatalf("process %d: %v", pid, err)
	}
	ms, err := p.CreateTime()
	if err != nil {
		t.Fatalf("create time: %v", err)
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func exited(cmd *exec.Cmd) (syscall.Signal, bool) {
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait() // a signalled process always reports an error; its status is read below
		close(done)
	}()
	select {
	case <-done:
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return ws.Signal(), true
		}
		return 0, true
	case <-time.After(5 * time.Second):
		return 0, false
	}
}

func TestTerminateSignalsTheListedProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix signals")
	}
	sess := agentSession(t, hostmonitor.Options{ProcessLimit: 5000})
	cmd := startHelper(t)
	pid := cmd.Process.Pid
	_, err := call(sess, SignalProcess, map[string]string{"pid": strconv.Itoa(pid)},
		url.Values{"p.startedAt": {startedAt(t, pid)}}, `{"signal":"TERM"}`)
	if err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if sig, ok := exited(cmd); !ok || sig != syscall.SIGTERM {
		t.Fatalf("helper after terminate: exited=%v signal=%v, want killed by SIGTERM", ok, sig)
	}
}

func TestKillNamesItsSignalInThePathAndTakesNoBody(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix signals")
	}
	var route plugin.Route
	for _, r := range Routes() {
		if r.ID == "server_monitor.process.signal" {
			route = r
		}
	}
	if route.Input == nil || route.Input.HasFields() {
		t.Fatalf("the fixed-signal route must declare an input without fields: %+v", route.Input)
	}
	smuggled := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, map[string]string{"pid": "1", "signal": "TERM"}, nil, []byte(`{"signal":"KILL"}`))
	if err := smuggled.ValidateSchema(route.Input); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("a body on the fixed-signal route = %v, want rejected", err)
	}
	sess := agentSession(t, hostmonitor.Options{ProcessLimit: 5000})
	cmd := startHelper(t)
	pid := cmd.Process.Pid
	_, err := call(sess, SignalProcess, map[string]string{"pid": strconv.Itoa(pid), "signal": "KILL"},
		url.Values{"p.startedAt": {startedAt(t, pid)}}, "")
	if err != nil {
		t.Fatalf("kill: %v", err)
	}
	if sig, ok := exited(cmd); !ok || sig != syscall.SIGKILL {
		t.Fatalf("helper after kill: exited=%v signal=%v, want killed by SIGKILL", ok, sig)
	}
}

func TestSignalLeavesAProcessThatReusedThePID(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix signals")
	}
	sess := agentSession(t, hostmonitor.Options{ProcessLimit: 5000})
	cmd := startHelper(t)
	_, err := call(sess, SignalProcess, map[string]string{"pid": strconv.Itoa(cmd.Process.Pid)},
		url.Values{"p.startedAt": {"2001-01-01T00:00:00Z"}}, `{"signal":"KILL"}`)
	if !errors.Is(err, plugin.ErrNotFound) || !strings.Contains(err.Error(), "another process") {
		t.Fatalf("signal with a stale start time = %v, want not found", err)
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("the process holding the PID was signalled: %v", err)
	}
}

func TestSignalWithoutAStartTimeIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix signals")
	}
	sess := agentSession(t, hostmonitor.Options{ProcessLimit: 5000})
	cmd := startHelper(t)
	pid := cmd.Process.Pid
	_, err := call(sess, SignalProcess, map[string]string{"pid": strconv.Itoa(pid)}, nil, `{"signal":"KILL"}`)
	if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), "start time") {
		t.Fatalf("signal without startedAt = %v, want refused", err)
	}
	local := hostmonitor.NewLocal(hostmonitor.Options{})
	err = local.SignalProcess(context.Background(), hostmonitor.ProcessSignal{ProcessTarget: hostmonitor.ProcessTarget{PID: int32(pid)}, Signal: "KILL"})
	if !errors.Is(err, hostmonitor.ErrInvalid) {
		t.Fatalf("host-side signal without a start time = %v, want refused", err)
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("the process was signalled without a start time: %v", err)
	}
}

func TestReadOnlyAgentRefusesSignals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix signals")
	}
	sess := agentSession(t, hostmonitor.Options{ProcessLimit: 5000, ReadOnly: true})
	cmd := startHelper(t)
	_, err := call(sess, SignalProcess, map[string]string{"pid": strconv.Itoa(cmd.Process.Pid)},
		url.Values{"p.startedAt": {startedAt(t, cmd.Process.Pid)}}, `{"signal":"KILL"}`)
	if !errors.Is(err, plugin.ErrForbidden) || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("signal on a read-only agent = %v, want forbidden", err)
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("read-only agent signalled the process: %v", err)
	}
}

func TestReniceChangesEveryThread(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("procfs")
	}
	sess := agentSession(t, hostmonitor.Options{ProcessLimit: 5000})
	cmd := startHelper(t)
	pid := cmd.Process.Pid
	tasks := filepath.Join("/proc", strconv.Itoa(pid), "task")
	deadline := time.Now().Add(5 * time.Second)
	for entries, _ := os.ReadDir(tasks); len(entries) < 2; entries, _ = os.ReadDir(tasks) {
		if time.Now().After(deadline) {
			t.Skip("helper did not start threads")
		}
		time.Sleep(20 * time.Millisecond)
	}
	_, err := call(sess, reniceIn(lowerNice), map[string]string{"pid": strconv.Itoa(pid)},
		url.Values{"p.startedAt": {startedAt(t, pid)}}, `{"nice":12}`)
	if err != nil {
		t.Fatalf("renice: %v", err)
	}
	entries, _ := os.ReadDir(tasks)
	for _, e := range entries {
		stat, err := os.ReadFile(filepath.Join(tasks, e.Name(), "stat"))
		if err != nil {
			continue
		}
		fields := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
		if fields[16] != "12" {
			t.Fatalf("thread %s nice = %s, want 12", e.Name(), fields[16])
		}
	}
}

func TestRaisingAPriorityIsPrivilegedAndTheWriteRouteCannotDoIt(t *testing.T) {
	routes := map[string]plugin.Route{}
	for _, r := range Routes() {
		routes[r.ID] = r
	}
	if r := routes["server_monitor.process.renice"]; r.Risk != plugin.RiskWrite {
		t.Fatalf("renice risk = %s, want write", r.Risk)
	}
	if r := routes["server_monitor.process.raise_priority"]; r.Risk != plugin.RiskPrivileged {
		t.Fatalf("raise priority risk = %s, want privileged", r.Risk)
	}
	sess := agentSession(t, hostmonitor.Options{ProcessLimit: 5000})
	started := url.Values{"p.startedAt": {"2026-01-01T00:00:00Z"}}
	for name, tc := range map[string]struct {
		handle plugin.Handler
		body   string
	}{
		"negative through the write route": {reniceIn(lowerNice), `{"nice":-5}`},
		"positive through the raise route": {reniceIn(raiseNice), `{"nice":5}`},
		"zero through the raise route":     {reniceIn(raiseNice), `{"nice":0}`},
	} {
		_, err := call(sess, tc.handle, map[string]string{"pid": "4242"}, started, tc.body)
		if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), "nice must be") {
			t.Errorf("%s = %v, want refused", name, err)
		}
	}
}

func TestServiceRoutesOnlyAcceptTheirOwnRiskClass(t *testing.T) {
	sess := agentSession(t, hostmonitor.Options{})
	change := serviceControl(hostmonitor.ServiceStartActions)
	_, err := call(sess, change, nil, url.Values{"p.unit": {"nginx.service"}}, `{"action":"stop"}`)
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("stop through the write route = %v, want refused", err)
	}
	for _, r := range Routes() {
		switch r.ID {
		case "server_monitor.service.change":
			if r.Risk != plugin.RiskWrite {
				t.Fatalf("change risk = %s", r.Risk)
			}
		case "server_monitor.service.interrupt", "server_monitor.process.signal", "server_monitor.process.send_signal":
			if r.Risk != plugin.RiskPrivileged {
				t.Fatalf("%s risk = %s, want privileged, as killing a database session is", r.ID, r.Risk)
			}
		}
		if r.Permission == "" || r.AuditEvent == "" || r.Risk == "" {
			t.Fatalf("route %s lacks permission, risk or audit", r.ID)
		}
	}
}

func TestOldAgentWithoutControlAsksForAnUpgrade(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/overview", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"hostname":"old"}`)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Transport: plugin.TransportAgent, Net: fakeHostMonitorNet{baseURL: srv.URL}})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	_, err = call(sess, SignalProcess, map[string]string{"pid": "4242"}, url.Values{"p.startedAt": {"2026-01-01T00:00:00Z"}}, `{"signal":"TERM"}`)
	if !errors.Is(err, plugin.ErrNotSupported) || !strings.Contains(err.Error(), "upgrade the agent") {
		t.Fatalf("signal on an old agent = %v, want an upgrade hint", err)
	}
	_, err = call(sess, Drives, nil, nil, "")
	if !errors.Is(err, plugin.ErrNotSupported) {
		t.Fatalf("drives on an old agent = %v, want not supported", err)
	}
}

type memStream struct {
	bytes.Buffer
	ctx context.Context
}

func (m *memStream) Close() error             { return nil }
func (m *memStream) Context() context.Context { return m.ctx }

func TestServiceJournalStreamsLogLines(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
printf '%s\n' '{"__REALTIME_TIMESTAMP":"1700000000000000","PRIORITY":"3","MESSAGE":"failed to bind\nport 80"}'
printf '%s\n' '{"__REALTIME_TIMESTAMP":"1700000001000000","PRIORITY":"6","MESSAGE":"started"}'
`
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	sess := agentSession(t, hostmonitor.Options{})
	out := &memStream{ctx: context.Background()}
	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, sess, nil, url.Values{"p.unit": {"nginx.service"}, "p.follow": {"false"}}, nil)
	if err := ServiceJournal(rc, out); err != nil {
		t.Fatalf("journal: %v", err)
	}
	want := "2023-11-14T22:13:20Z ERROR failed to bind\\nport 80\n2023-11-14T22:13:21Z started\n"
	if out.String() != want {
		t.Fatalf("journal lines = %q, want %q", out.String(), want)
	}
}
