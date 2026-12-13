package dockerengine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	dockerclient "github.com/moby/moby/client"
)

// The daemon keeps a TTY exec alive after its attach connection closes, so
// every terminal exec carries a marker in its environment and closing the
// stream hangs up whatever still carries it inside the container, the
// shell's children included. The marker lives in the environment because
// the daemon reports only host PIDs, which mean nothing inside the container.
const execMarkerEnv = "SHELLCN_EXEC"

const reapScript = `t="` + execMarkerEnv + `=$1"
sig() { for p in /proc/[0-9]*; do grep -q "$t" "$p/environ" 2>/dev/null && kill -"$1" "${p#/proc/}" 2>/dev/null; done; }
sig HUP; sleep 2; sig KILL`

const reapTimeout = 5 * time.Second

func newExecMarker() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func reapExec(cli *dockerclient.Client, containerID, execID, marker string) {
	ctx, cancel := context.WithTimeout(context.Background(), reapTimeout)
	defer cancel()
	info, err := cli.ExecInspect(ctx, execID, dockerclient.ExecInspectOptions{})
	if err != nil || !info.Running {
		return
	}
	reaper, err := cli.ExecCreate(ctx, containerID, dockerclient.ExecCreateOptions{
		Cmd: []string{"sh", "-c", reapScript, "sh", marker},
	})
	if err != nil {
		return
	}
	_, _ = cli.ExecStart(ctx, reaper.ID, dockerclient.ExecStartOptions{Detach: true})
}
