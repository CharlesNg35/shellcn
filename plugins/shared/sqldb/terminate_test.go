package sqldb

import (
	"context"
	"sync"
	"testing"
	"time"
)

type terminableConn struct {
	QueryConn
	once       sync.Once
	terminated chan struct{}
}

func (c *terminableConn) Terminate() { c.once.Do(func() { close(c.terminated) }) }

func shortGrace(t *testing.T) {
	was := terminateGrace
	terminateGrace = 50 * time.Millisecond
	t.Cleanup(func() { terminateGrace = was })
}

func TestWatchCancelTerminatesAStatementThatOutlivesItsCancel(t *testing.T) {
	shortGrace(t)
	conn := &terminableConn{terminated: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	stop := watchCancel(ctx, conn)
	defer stop()

	cancel()
	select {
	case <-conn.terminated:
	case <-time.After(2 * time.Second):
		t.Fatal("a statement still running after its cancel and the grace was not terminated")
	}
}

func TestWatchCancelLeavesAStatementThatStopsInTime(t *testing.T) {
	shortGrace(t)
	for name, cancelled := range map[string]bool{"cancelled and stopped": true, "never cancelled": false} {
		t.Run(name, func(t *testing.T) {
			conn := &terminableConn{terminated: make(chan struct{})}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stop := watchCancel(ctx, conn)
			if cancelled {
				cancel()
			}
			stop()
			select {
			case <-conn.terminated:
				t.Fatal("terminated a statement that had already returned")
			case <-time.After(4 * terminateGrace):
			}
		})
	}
}
