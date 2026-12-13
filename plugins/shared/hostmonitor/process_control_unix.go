//go:build unix

package hostmonitor

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/unix"
)

func sendSignal(ctx context.Context, p *process.Process, name string) error {
	sig := unix.SignalNum("SIG" + name)
	if sig == 0 {
		return failure(ErrUnsupported, "signal %s is not available on this host", name)
	}
	return p.SendSignalWithContext(ctx, sig)
}

// setNice renices every thread: on Linux setpriority(PRIO_PROCESS) changes
// only the one thread it names, so the main thread alone would leave the rest
// of a multi-threaded process at its old priority.
func setNice(pid int32, nice int) error {
	if runtime.GOOS != "linux" {
		return unix.Setpriority(unix.PRIO_PROCESS, int(pid), nice)
	}
	tasks, err := os.ReadDir(filepath.Join(procRoot(), strconv.Itoa(int(pid)), "task"))
	if err != nil {
		return unix.Setpriority(unix.PRIO_PROCESS, int(pid), nice)
	}
	changed := false
	var last error
	for _, task := range tasks {
		tid, err := strconv.Atoi(task.Name())
		if err != nil {
			continue
		}
		if err := unix.Setpriority(unix.PRIO_PROCESS, tid, nice); err != nil {
			last = err
			continue
		}
		changed = true
	}
	if !changed && last != nil {
		return last
	}
	return nil
}

func procRoot() string {
	if root := os.Getenv("HOST_PROC"); root != "" {
		return root
	}
	return "/proc"
}
