package server

import (
	"context"
	"sync"
	"testing"
	"time"
)

type frameLog struct {
	mu      sync.Mutex
	frames  []any
	stopped bool
	late    bool
	fail    bool
}

func (l *frameLog) write(frame any) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		l.late = true
	}
	l.frames = append(l.frames, frame)
	return !l.fail
}

func (l *frameLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.frames)
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAITurnHeartbeatPingsUntilStopped(t *testing.T) {
	log := &frameLog{}
	stop := startAITurnHeartbeat(context.Background(), 2*time.Millisecond, log.write)
	waitFor(t, func() bool { return log.count() >= 3 })
	stop()
	log.mu.Lock()
	log.stopped = true
	log.mu.Unlock()
	time.Sleep(10 * time.Millisecond)
	stop()

	if log.late {
		t.Fatal("heartbeat wrote after stop returned")
	}
	for _, f := range log.frames {
		if ping, ok := f.(aiPingFrame); !ok || ping.Type != "ping" {
			t.Fatalf("frame = %#v, want ping", f)
		}
	}
}

func TestAITurnHeartbeatEndsWithTurnContext(t *testing.T) {
	log := &frameLog{}
	ctx, cancel := context.WithCancel(context.Background())
	stop := startAITurnHeartbeat(ctx, time.Millisecond, log.write)
	waitFor(t, func() bool { return log.count() >= 1 })
	cancel()
	done := make(chan struct{})
	go func() {
		stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stop blocked after the turn context ended")
	}
}

func TestAITurnHeartbeatStopsWhenWriteFails(t *testing.T) {
	log := &frameLog{fail: true}
	stop := startAITurnHeartbeat(context.Background(), time.Millisecond, log.write)
	defer stop()
	waitFor(t, func() bool { return log.count() >= 1 })
	time.Sleep(10 * time.Millisecond)
	if got := log.count(); got != 1 {
		t.Fatalf("writes after failure = %d, want 1", got)
	}
}
