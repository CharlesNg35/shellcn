package hostmonitor

import (
	"bytes"
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const serviceControlTimeout = 90 * time.Second

func (l *Local) ControlService(ctx context.Context, req ServiceControl) error {
	if err := l.writable(); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, serviceControlTimeout)
	defer cancel()
	switch runtime.GOOS {
	case "linux":
		return runServiceCommand(ctx, "systemctl", req.Unit, req.Action, "--no-ask-password", req.Action, "--", req.Unit)
	case "windows":
		return windowsServiceControl(ctx, req)
	default:
		return failure(ErrUnsupported, "service control is not supported on %s", runtime.GOOS)
	}
}

func windowsServiceControl(ctx context.Context, req ServiceControl) error {
	switch req.Action {
	case "start", "stop":
		return runServiceCommand(ctx, "sc.exe", req.Unit, req.Action, req.Action, req.Unit)
	case "restart":
		if err := runServiceCommand(ctx, "sc.exe", req.Unit, "stop", "stop", req.Unit); err != nil {
			return err
		}
		return runServiceCommand(ctx, "sc.exe", req.Unit, "start", "start", req.Unit)
	case "enable":
		return runServiceCommand(ctx, "sc.exe", req.Unit, req.Action, "config", req.Unit, "start=", "auto")
	case "disable":
		return runServiceCommand(ctx, "sc.exe", req.Unit, req.Action, "config", req.Unit, "start=", "disabled")
	default:
		return failure(ErrUnsupported, "%s is not supported for Windows services", req.Action)
	}
}

// runServiceCommand runs a service manager and turns its failure output into
// the reason the user sees.
func runServiceCommand(ctx context.Context, tool, unit, action string, args ...string) error {
	path, err := exec.LookPath(tool)
	if err != nil {
		return failure(ErrUnsupported, "%s is not available to the agent; run the native agent on the host", tool)
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return failure(ErrFailed, "%s %s did not finish in time", action, unit)
		}
		return serviceFailure(unit, action, strings.TrimSpace(out.String()), err)
	}
	return nil
}

func serviceFailure(unit, action, output string, err error) error {
	if output == "" {
		output = err.Error()
	}
	lower := strings.ToLower(output)
	switch {
	case strings.Contains(lower, "not found"), strings.Contains(lower, "not loaded"), strings.Contains(lower, "does not exist"):
		return failure(ErrGone, "%s", output)
	case strings.Contains(lower, "access denied"), strings.Contains(lower, "authentication required"), strings.Contains(lower, "permission denied"):
		return failure(ErrDenied, "%s %s: %s; run the agent as root", action, unit, output)
	default:
		return failure(ErrFailed, "%s", output)
	}
}
