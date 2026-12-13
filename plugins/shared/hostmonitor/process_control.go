package hostmonitor

import (
	"context"
	"errors"
	"os"
	"syscall"

	"github.com/shirou/gopsutil/v4/process"
)

func (l *Local) SignalProcess(ctx context.Context, req ProcessSignal) error {
	if err := l.writable(); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	p, err := l.target(ctx, req.ProcessTarget)
	if err != nil {
		return err
	}
	return hostError(sendSignal(ctx, p, normalizeSignal(req.Signal)), req.PID)
}

func (l *Local) ReniceProcess(ctx context.Context, req ProcessRenice) error {
	if err := l.writable(); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	p, err := l.target(ctx, req.ProcessTarget)
	if err != nil {
		return err
	}
	return hostError(setNice(p.Pid, req.Nice), req.PID)
}

func (l *Local) writable() error {
	if l.opts.ReadOnly {
		return failure(ErrReadOnly, "this agent was started read-only")
	}
	return nil
}

// target resolves the process a request names, refusing the agent itself, a
// request without the start time the user saw, and a PID that now belongs to a
// process started after that one.
func (l *Local) target(ctx context.Context, t ProcessTarget) (*process.Process, error) {
	if int(t.PID) == os.Getpid() {
		return nil, failure(ErrInvalid, "process %d is the agent itself", t.PID)
	}
	p, err := process.NewProcessWithContext(ctx, t.PID)
	if err != nil {
		return nil, failure(ErrGone, "process %d is no longer running", t.PID)
	}
	if t.StartedAt == "" {
		return nil, failure(ErrInvalid, "process %d was named without its start time, so a reused PID could not be told apart", t.PID)
	}
	created, err := p.CreateTimeWithContext(ctx)
	if err != nil || unixMillis(created) != t.StartedAt {
		return nil, failure(ErrGone, "process %d has exited and its PID now belongs to another process", t.PID)
	}
	return p, nil
}

func hostError(err error, pid int32) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrUnsupported), errors.Is(err, ErrInvalid):
		return err
	case errors.Is(err, syscall.ESRCH), errors.Is(err, os.ErrProcessDone):
		return failure(ErrGone, "process %d is no longer running", pid)
	case errors.Is(err, syscall.EPERM), errors.Is(err, syscall.EACCES):
		return failure(ErrDenied, "the agent may not change process %d; run the agent as root", pid)
	default:
		return failure(ErrFailed, "process %d: %v", pid, err)
	}
}
