//go:build !unix

package hostmonitor

import (
	"context"

	"github.com/shirou/gopsutil/v4/process"
)

func sendSignal(ctx context.Context, p *process.Process, name string) error {
	switch name {
	case "TERM", "KILL":
		return p.KillWithContext(ctx)
	default:
		return failure(ErrUnsupported, "signal %s is not available on this host", name)
	}
}

func setNice(int32, int) error {
	return failure(ErrUnsupported, "changing a process priority is not supported on this host")
}
