package plugin

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureLog(t *testing.T) *lockedBuffer {
	t.Helper()
	buf := &lockedBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

const secretText = "password=hunter2"

func TestSafelyTurnsAPanicIntoAnErrorWithoutLoggingItsText(t *testing.T) {
	logs := captureLog(t)
	err := Safely("test.pump", func() error { panic(secretText) })
	if !errors.Is(err, ErrPanicked) {
		t.Fatalf("want ErrPanicked, got %v", err)
	}
	if strings.Contains(err.Error(), secretText) {
		t.Fatalf("the panic value reached the error: %v", err)
	}
	out := logs.String()
	if !strings.Contains(out, "where=test.pump") || !strings.Contains(out, "panic=string") || !strings.Contains(out, "stack=") {
		t.Fatalf("panic not logged with where, type and stack: %s", out)
	}
	if strings.Contains(out, "hunter2") {
		t.Fatalf("the panic value reached the log: %s", out)
	}
	if status, _ := HTTPStatusFor(err); status == http.StatusOK {
		t.Fatal("a panic must not read as success")
	}
}

func TestSafelyKeepsARuntimeErrorsMessage(t *testing.T) {
	logs := captureLog(t)
	_ = Safely("test.index", func() error {
		var s []int
		_ = s[3]
		return nil
	})
	if !strings.Contains(logs.String(), "index out of range") {
		t.Fatalf("runtime error message missing: %s", logs.String())
	}
}

func TestSafelyPassesTheResultThrough(t *testing.T) {
	want := errors.New("upstream closed")
	if err := Safely("test.ok", func() error { return want }); !errors.Is(err, want) {
		t.Fatalf("got %v", err)
	}
}

func TestSafelyLetsAnAbortedHandlerAbort(t *testing.T) {
	defer func() {
		if r := recover(); r != http.ErrAbortHandler { //nolint:errorlint // the recovered value itself is compared
			t.Fatalf("want ErrAbortHandler re-panicked, got %v", r)
		}
	}()
	_ = Safely("test.abort", func() error { panic(http.ErrAbortHandler) })
	t.Fatal("unreachable")
}

func TestGoErrDeliversAPanicToItsWaiter(t *testing.T) {
	captureLog(t)
	select {
	case err := <-GoErr("test.goerr", func() error { panic(secretText) }):
		if !errors.Is(err, ErrPanicked) {
			t.Fatalf("want ErrPanicked, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter was left hanging")
	}
}

func TestGoRecoversAndLogs(t *testing.T) {
	logs := captureLog(t)
	done := make(chan struct{})
	Go("test.go", func() {
		defer close(done)
		panic(secretText)
	})
	<-done
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(logs.String(), "where=test.go") {
		if time.Now().After(deadline) {
			t.Fatal("panic not logged")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestGuardRecoversACallbackOnItsOwnGoroutine(t *testing.T) {
	logs := captureLog(t)
	done := make(chan struct{})
	time.AfterFunc(time.Millisecond, Guard("test.timer", func() {
		defer close(done)
		panic(secretText)
	}))
	<-done
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(logs.String(), "where=test.timer") {
		if time.Now().After(deadline) {
			t.Fatal("panic not logged")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Contains(logs.String(), "hunter2") {
		t.Fatalf("the panic value was logged: %s", logs.String())
	}
}

func TestContainHoldsEvenAnAbortedHandler(t *testing.T) {
	captureLog(t)
	err := Contain("test.locked", func() error { panic(http.ErrAbortHandler) })
	if !errors.Is(err, ErrPanicked) {
		t.Fatalf("Contain = %v, want ErrPanicked", err)
	}
}
