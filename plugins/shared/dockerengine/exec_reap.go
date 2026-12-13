package dockerengine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"time"

	dockerclient "github.com/moby/moby/client"
)

// Closing a terminal ends its exec the way an ssh or docker exec hangup does.
// The daemon keeps a TTY exec running after its attach connection closes, so
// every terminal exec carries a marker in its environment (the daemon reports
// only host PIDs, which mean nothing inside the container). On close, every
// marked process gets SIGHUP; after a grace period the exec's root shell
// alone gets SIGKILL if it is still there. Children that ignore SIGHUP, such
// as nohup jobs, keep running, as they would after a hangup.
const (
	execMarkerEnv = "SHELLCN_EXEC"
	reaperEnv     = "SHELLCN_REAPER"
)

// reapScript runs in the container with only POSIX sh builtins and /proc
// reads: grep when the image has it, otherwise read, which keeps every byte
// but NUL in dash and bash. It first checks that it can find its own marker,
// so an image where neither works says so (exit 3) instead of doing nothing.
// Mode "hup" signals every marked process; "kill" only a marked process whose
// parent is outside the container (PPid 0), i.e. the exec's root.
const reapScript = `m="` + execMarkerEnv + `=$2"
if command -v grep >/dev/null 2>&1; then
  has() { grep -q "$1" "/proc/$2/environ" 2>/dev/null; }
else
  has() { e=; IFS= read -r e 2>/dev/null <"/proc/$2/environ"; case $e in *"$1"*) return 0;; esac; return 1; }
fi
has "` + reaperEnv + `=$2" $$ || exit 3
for d in /proc/[0-9]*; do
  p=${d#/proc/}
  [ "$p" = "$$" ] && continue
  has "$m" "$p" || continue
  if [ "$1" = hup ]; then kill -HUP "$p" 2>/dev/null; continue; fi
  pp=; while read -r k v; do [ "$k" = PPid: ] && pp=$v; done 2>/dev/null <"$d/status"
  [ "$pp" = 0 ] && kill -KILL "$p" 2>/dev/null
done
exit 0`

const (
	reapExitUnreadable = 3
	reapExitNoShell    = 127
)

var (
	reapGrace   = 2 * time.Second
	reapTimeout = 10 * time.Second
	reapPoll    = 100 * time.Millisecond
)

func newExecMarker() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// reapExec hangs up a closed terminal's exec if it is still running.
func reapExec(cli *dockerclient.Client, containerID, execID, marker string) {
	ctx, cancel := context.WithTimeout(context.Background(), reapTimeout)
	defer cancel()
	if !execRunning(ctx, cli, execID) {
		return
	}
	if !runReaper(ctx, cli, containerID, marker, "hup") {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(reapGrace):
	}
	if execRunning(ctx, cli, execID) {
		runReaper(ctx, cli, containerID, marker, "kill")
	}
}

func execRunning(ctx context.Context, cli *dockerclient.Client, execID string) bool {
	info, err := cli.ExecInspect(ctx, execID, dockerclient.ExecInspectOptions{})
	return err == nil && info.Running
}

// runReaper runs one reaper pass to completion and reports whether the
// container could be reaped at all.
func runReaper(ctx context.Context, cli *dockerclient.Client, containerID, marker, mode string) bool {
	created, err := cli.ExecCreate(ctx, containerID, dockerclient.ExecCreateOptions{
		Cmd: []string{"sh", "-c", reapScript, "sh", mode, marker},
		Env: []string{reaperEnv + "=" + marker},
	})
	if err == nil {
		_, err = cli.ExecStart(ctx, created.ID, dockerclient.ExecStartOptions{Detach: true})
	}
	if err != nil {
		slog.Warn("terminal closed but its shell could not be ended", "container", containerID, "err", err)
		return false
	}
	for {
		info, err := cli.ExecInspect(ctx, created.ID, dockerclient.ExecInspectOptions{})
		if err != nil {
			return false
		}
		if !info.Running {
			switch info.ExitCode {
			case 0:
				return true
			case reapExitUnreadable:
				slog.Warn("terminal closed but its shell keeps running: the container's sh cannot read process environments", "container", containerID)
			case reapExitNoShell:
				slog.Warn("terminal closed but its shell keeps running: the container has no sh", "container", containerID)
			default:
				slog.Warn("terminal closed but ending its shell failed", "container", containerID, "exit", info.ExitCode)
			}
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(reapPoll):
		}
	}
}
