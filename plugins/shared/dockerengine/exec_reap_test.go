package dockerengine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	dockerclient "github.com/moby/moby/client"
)

type reapDaemon struct {
	mu       sync.Mutex
	running  bool
	hupEnds  bool
	exitCode int
	modes    []string
	env      [][]any
	reapers  int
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
		case strings.HasPrefix(p, "/exec/reaper") && strings.HasSuffix(p, "/json"):
			_ = json.NewEncoder(w).Encode(map[string]any{"Running": false, "ExitCode": d.exitCode})
		case r.Method == http.MethodPost && p == "/containers/c1/exec":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cmd, _ := body["Cmd"].([]any)
			env, _ := body["Env"].([]any)
			d.modes = append(d.modes, cmd[4].(string))
			d.env = append(d.env, env)
			d.reapers++
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "reaper" + string(rune('0'+d.reapers))})
		case r.Method == http.MethodPost && strings.HasSuffix(p, "/start"):
			if d.hupEnds {
				d.running = false
			}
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

func fastReap(t *testing.T) {
	t.Helper()
	grace, poll := reapGrace, reapPoll
	reapGrace, reapPoll = 10*time.Millisecond, time.Millisecond
	t.Cleanup(func() { reapGrace, reapPoll = grace, poll })
}

func TestClosingAShellHangsUpThenKillsOnlyASurvivingRoot(t *testing.T) {
	fastReap(t)
	d := &reapDaemon{running: true}
	reapExec(newReapClient(t, d), "c1", "shell", "m1")
	if strings.Join(d.modes, ",") != "hup,kill" {
		t.Fatalf("reaper passes = %v, want hup then kill", d.modes)
	}
	if len(d.env[0]) != 1 || d.env[0][0] != reaperEnv+"=m1" {
		t.Fatalf("reaper env = %v, want its own probe marker", d.env[0])
	}
}

func TestAShellThatEndsOnHangupIsNotKilled(t *testing.T) {
	fastReap(t)
	d := &reapDaemon{running: true, hupEnds: true}
	reapExec(newReapClient(t, d), "c1", "shell", "m1")
	if strings.Join(d.modes, ",") != "hup" {
		t.Fatalf("reaper passes = %v, want hup only", d.modes)
	}
}

func TestClosingAShellThatAlreadyExitedStartsNothing(t *testing.T) {
	d := &reapDaemon{}
	reapExec(newReapClient(t, d), "c1", "shell", "m1")
	if d.reapers != 0 {
		t.Fatalf("no reaper for an exited exec, got %v", d.modes)
	}
}

func TestAReaperThatCannotReadEnvironmentsStopsAtTheWarning(t *testing.T) {
	fastReap(t)
	d := &reapDaemon{running: true, exitCode: reapExitUnreadable}
	reapExec(newReapClient(t, d), "c1", "shell", "m1")
	if strings.Join(d.modes, ",") != "hup" {
		t.Fatalf("reaper passes = %v, want one attempt", d.modes)
	}
}

func TestTerminalExecsCarryUniqueMarkers(t *testing.T) {
	a, b := newExecMarker(), newExecMarker()
	if len(a) != 32 || a == b {
		t.Fatalf("markers must be unique 128-bit hex, got %q %q", a, b)
	}
}

// The script itself, run by the host's sh against real processes.

func startMarked(t *testing.T, marker string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	if marker != "" {
		cmd.Env = append(cmd.Env, execMarkerEnv+"="+marker)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	return cmd
}

// hangupsReachChildren undoes an inherited SIGHUP ignore (a test run under
// nohup, say): ignored dispositions survive exec, so the children would shrug
// the hangup off. Children of a Go process start with the default action for
// every signal it handles.
func hangupsReachChildren(t *testing.T) {
	t.Helper()
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGHUP)
	t.Cleanup(func() { signal.Stop(c) })
}

func ignoresHangup(t *testing.T, pid int) bool {
	t.Helper()
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(b)) {
		if mask, ok := strings.CutPrefix(line, "SigIgn:"); ok {
			bits, err := strconv.ParseUint(strings.TrimSpace(mask), 16, 64)
			if err != nil {
				t.Fatal(err)
			}
			return bits&(1<<(syscall.SIGHUP-1)) != 0
		}
	}
	t.Fatalf("pid %d has no SigIgn line", pid)
	return false
}

// Start returns before the kernel publishes the new image's environment, so
// the reaper could miss a marker that is not in /proc yet.
func waitForCmdline(t *testing.T, cmd *exec.Cmd, args ...string) {
	t.Helper()
	want := strings.Join(args, "\x00") + "\x00"
	path := "/proc/" + strconv.Itoa(cmd.Process.Pid) + "/cmdline"
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if b, _ := os.ReadFile(path); string(b) == want {
			return
		}
	}
	t.Fatalf("pid %d never ran %q", cmd.Process.Pid, args)
}

func exitedBy(cmd *exec.Cmd, within time.Duration) (syscall.Signal, bool) {
	done := make(chan *os.ProcessState, 1)
	go func() { st, _ := cmd.Process.Wait(); done <- st }()
	select {
	case st := <-done:
		if ws, ok := st.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return ws.Signal(), true
		}
		return 0, true
	case <-time.After(within):
		return 0, false
	}
}

func runScript(t *testing.T, path, mode, marker string, probe bool) int {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", reapScript, "sh", mode, marker)
	cmd.Env = []string{"PATH=" + path, "AA=first"}
	if probe {
		cmd.Env = append(cmd.Env, reaperEnv+"="+marker)
	}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0
}

func TestReapScriptHangsUpMarkedProcessesAndSparesHangupIgnorers(t *testing.T) {
	if _, err := os.Stat("/proc/self/environ"); err != nil {
		t.Skip("needs /proc")
	}
	hangupsReachChildren(t)
	for name, path := range map[string]string{"with grep": os.Getenv("PATH"), "builtins only": "/nonexistent"} {
		t.Run(name, func(t *testing.T) {
			marker := newExecMarker()
			shell := startMarked(t, marker, "sleep", "30")
			nohup := startMarked(t, marker, "sh", "-c", `trap "" HUP; exec sleep 30`)
			other := startMarked(t, "", "sleep", "30")
			for _, cmd := range []*exec.Cmd{shell, nohup, other} {
				waitForCmdline(t, cmd, "sleep", "30")
			}
			if ignoresHangup(t, shell.Process.Pid) {
				t.Fatal("the marked process inherited an ignored SIGHUP, so no hangup can end it")
			}
			if code := runScript(t, path, "hup", marker, true); code != 0 {
				t.Fatalf("hup pass exit %d", code)
			}
			if sig, ok := exitedBy(shell, 3*time.Second); !ok || sig != syscall.SIGHUP {
				t.Fatalf("marked process: exited=%v signal=%v, want SIGHUP", ok, sig)
			}
			if code := runScript(t, path, "kill", marker, true); code != 0 {
				t.Fatalf("kill pass exit %d", code)
			}
			if _, ok := exitedBy(nohup, 300*time.Millisecond); ok {
				t.Fatal("a HUP-ignoring child that is not the exec's root must survive")
			}
			if _, ok := exitedBy(other, 100*time.Millisecond); ok {
				t.Fatal("an unmarked process must survive")
			}
		})
	}
}

func TestReapScriptSaysWhenItCannotFindItsMarker(t *testing.T) {
	if code := runScript(t, "/nonexistent", "hup", newExecMarker(), false); code != reapExitUnreadable {
		t.Fatalf("exit = %d, want %d", code, reapExitUnreadable)
	}
}
