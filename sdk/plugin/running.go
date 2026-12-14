package plugin

import (
	"context"
	"sync"
	"time"
)

// Running tracks a session's in-flight work (queries, scans) so it can all be
// cancelled at once, for a Cancel route or Close. V is what CancelAll returns
// for each, such as a server-side query id to kill as well. The zero value is
// ready to use.
type Running[V any] struct {
	mu      sync.Mutex
	next    uint64
	entries map[uint64]running[V]
}

type running[V any] struct {
	cancel context.CancelFunc
	value  V
}

// Begin derives the work's context, bounded by timeout when it is positive,
// and tracks it until the returned release runs.
func (r *Running[V]) Begin(parent context.Context, timeout time.Duration) (context.Context, func()) {
	var zero V
	return r.BeginWith(parent, timeout, zero)
}

// BeginWith is Begin carrying value for CancelAll to return.
func (r *Running[V]) BeginWith(parent context.Context, timeout time.Duration, value V) (context.Context, func()) {
	var ctx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(parent, timeout)
	} else {
		ctx, cancel = context.WithCancel(parent)
	}
	r.mu.Lock()
	if r.entries == nil {
		r.entries = map[uint64]running[V]{}
	}
	r.next++
	id := r.next
	r.entries[id] = running[V]{cancel: cancel, value: value}
	r.mu.Unlock()
	return ctx, func() {
		cancel()
		r.mu.Lock()
		delete(r.entries, id)
		r.mu.Unlock()
	}
}

// Len is the number of tracked entries.
func (r *Running[V]) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}

// CancelAll cancels everything tracked and returns their values.
func (r *Running[V]) CancelAll() []V {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]V, 0, len(r.entries))
	for id, e := range r.entries {
		e.cancel()
		out = append(out, e.value)
		delete(r.entries, id)
	}
	return out
}
