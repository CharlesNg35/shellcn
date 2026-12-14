package plugin

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrCancelled is the cause (context.Cause) of work that Running cancelled
// on request or on Close, as opposed to a timeout or the caller leaving.
var ErrCancelled = errors.New("cancelled")

// Running tracks a session's in-flight work (queries, scans) so it can be
// cancelled one by one, all at once, or for good when the session closes. V is
// what identifies an entry, such as a request id or a server-side query id to
// kill as well. The zero value is ready to use.
type Running[V any] struct {
	mu      sync.Mutex
	next    uint64
	entries map[uint64]running[V]
	closed  chan struct{}
	isShut  bool
}

type running[V any] struct {
	cancel context.CancelCauseFunc
	value  V
}

// Begin derives the work's context, bounded by timeout when it is positive,
// and tracks it until the returned release runs. After Close the context is
// already cancelled.
func (r *Running[V]) Begin(parent context.Context, timeout time.Duration) (context.Context, func()) {
	var zero V
	return r.BeginWith(parent, timeout, zero)
}

// BeginWith is Begin carrying value for Cancel and CancelAll.
func (r *Running[V]) BeginWith(parent context.Context, timeout time.Duration, value V) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(parent)
	stop := func() { cancel(nil) }
	if timeout > 0 {
		var cancelTimeout context.CancelFunc
		ctx, cancelTimeout = context.WithTimeout(ctx, timeout)
		stop = func() { cancelTimeout(); cancel(nil) }
	}
	r.mu.Lock()
	if r.isShut {
		r.mu.Unlock()
		cancel(ErrCancelled)
		return ctx, stop
	}
	if r.entries == nil {
		r.entries = map[uint64]running[V]{}
	}
	r.next++
	id := r.next
	r.entries[id] = running[V]{cancel: cancel, value: value}
	r.mu.Unlock()
	return ctx, func() {
		stop()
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

// Cancel cancels the tracked entries whose value matches and returns their
// values. match runs without the lock held, so it may call back into r.
func (r *Running[V]) Cancel(match func(V) bool) []V {
	r.mu.Lock()
	snapshot := make(map[uint64]V, len(r.entries))
	for id, e := range r.entries {
		snapshot[id] = e.value
	}
	r.mu.Unlock()
	var picked []uint64
	for id, v := range snapshot {
		if match(v) {
			picked = append(picked, id)
		}
	}
	var out []V
	var cancels []context.CancelCauseFunc
	r.mu.Lock()
	for _, id := range picked {
		if e, ok := r.entries[id]; ok {
			cancels = append(cancels, e.cancel)
			out = append(out, e.value)
			delete(r.entries, id)
		}
	}
	r.mu.Unlock()
	for _, cancel := range cancels {
		cancel(ErrCancelled)
	}
	return out
}

// CancelAll cancels everything tracked and returns their values.
func (r *Running[V]) CancelAll() []V {
	return r.Cancel(func(V) bool { return true })
}

// Close cancels everything tracked and every later Begin; Done is closed.
func (r *Running[V]) Close() []V {
	r.mu.Lock()
	if !r.isShut {
		r.isShut = true
		if r.closed == nil {
			r.closed = make(chan struct{})
		}
		close(r.closed)
	}
	r.mu.Unlock()
	return r.CancelAll()
}

// Closed reports whether Close has run.
func (r *Running[V]) Closed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.isShut
}

// Done is closed by Close, for streams that must end with the session.
func (r *Running[V]) Done() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed == nil {
		r.closed = make(chan struct{})
	}
	return r.closed
}
