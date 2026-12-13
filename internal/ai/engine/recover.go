package engine

import (
	"fmt"
	"log/slog"
	"runtime"
	"runtime/debug"
)

// InternalErrorText is what the user sees when a turn ends on a panic.
const InternalErrorText = "The assistant hit an internal error. Try again."

// LogPanic logs a panic recovered at a goroutine boundary with its stack. A
// panic value can carry prompt or provider text, so only a runtime error's own
// message is kept; any other value is reported by its type.
func LogPanic(logger *slog.Logger, where string, recovered any) {
	if logger == nil {
		logger = slog.Default()
	}
	what := fmt.Sprintf("%T", recovered)
	if rerr, ok := recovered.(runtime.Error); ok {
		what = rerr.Error()
	}
	logger.Error("recovered panic", "where", where, "panic", what, "stack", string(debug.Stack()))
}

// InternalErrorEvent ends a turn that panicked.
func InternalErrorEvent() StreamEvent {
	return StreamEvent{Type: EventError, Err: InternalErrorText}
}
