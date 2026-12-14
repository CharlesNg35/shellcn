package plugin

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"runtime/debug"
)

// ErrPanicked marks work that ended in a recovered panic. It carries no status
// of its own, so a client sees an internal error with a ref, never the panic.
var ErrPanicked = errors.New("internal error")

// Go runs fn on a new goroutine. A panic there would end the whole gateway, so
// it is recovered and logged under where instead.
func Go(where string, fn func()) {
	go Guard(where, fn)()
}

// Guard wraps fn so a panic in it is recovered and logged under where. Pass it
// to anything that runs a callback on its own goroutine: time.AfterFunc,
// context.AfterFunc, sync.WaitGroup.Go.
func Guard(where string, fn func()) func() {
	return func() {
		defer recoverAndLog(where)
		fn()
	}
}

// GoErr runs fn on a new goroutine and delivers its result, or ErrPanicked if
// it panics, on the returned channel, so a caller waiting on it is never left
// hanging.
func GoErr(where string, fn func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- Safely(where, fn) }()
	return done
}

// Safely runs fn and turns a panic in it into an ErrPanicked error, logged
// under where. Use it where plugin or third-party code runs outside an HTTP
// handler's own recovery.
func Safely(where string, fn func() error) error {
	return safely(where, fn, false)
}

// Contain is Safely for a call made while holding a lock or other state that
// must be released: it turns every panic into ErrPanicked, http.ErrAbortHandler
// included, so nothing unwinds past the caller.
func Contain(where string, fn func() error) error {
	return safely(where, fn, true)
}

func safely(where string, fn func() error, containAbort bool) (err error) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		if err, ok := r.(error); ok && errors.Is(err, http.ErrAbortHandler) && !containAbort {
			panic(r)
		}
		LogPanic(nil, where, r)
		err = fmt.Errorf("%w: panic in %s", ErrPanicked, where)
	}()
	return fn()
}

func recoverAndLog(where string) {
	if r := recover(); r != nil {
		LogPanic(nil, where, r)
	}
}

// LogPanic logs a recovered panic with its stack. A panic value can carry
// user, prompt or upstream text, so only a runtime error's own message is
// kept; any other value is reported by its type.
func LogPanic(logger *slog.Logger, where string, recovered any) {
	if logger == nil {
		logger = slog.Default()
	}
	logger.Error("recovered panic", "where", where, "panic", PanicSummary(recovered), "stack", string(debug.Stack()))
}

// PanicSummary is the loggable description of a panic value.
func PanicSummary(recovered any) string {
	var rerr runtime.Error
	if err, ok := recovered.(error); ok && errors.As(err, &rerr) {
		return rerr.Error()
	}
	return fmt.Sprintf("%T", recovered)
}
