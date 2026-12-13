package ai

import (
	"context"
	"sync"
)

// conversationLocks serialises turns per conversation. Waiting honours ctx, so
// a client that gives up does not leave a queued turn behind.
type conversationLocks struct {
	mu    sync.Mutex
	slots map[string]*turnSlot
}

type turnSlot struct {
	ch      chan struct{}
	waiters int
}

func (l *conversationLocks) lock(ctx context.Context, convID string) (func(), error) {
	l.mu.Lock()
	if l.slots == nil {
		l.slots = map[string]*turnSlot{}
	}
	slot := l.slots[convID]
	if slot == nil {
		slot = &turnSlot{ch: make(chan struct{}, 1)}
		l.slots[convID] = slot
	}
	slot.waiters++
	l.mu.Unlock()

	release := func() {
		l.mu.Lock()
		slot.waiters--
		if slot.waiters == 0 {
			delete(l.slots, convID)
		}
		l.mu.Unlock()
	}
	select {
	case slot.ch <- struct{}{}:
		return func() { <-slot.ch; release() }, nil
	case <-ctx.Done():
		release()
		return nil, ctx.Err()
	}
}
