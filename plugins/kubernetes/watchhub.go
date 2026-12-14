package kubernetes

import (
	"context"
	"sync"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
)

// feedKey identifies one upstream watch; single-object feeds set FieldSelector to
// metadata.name so the upstream streams only that object.
type feedKey struct {
	GVR           schema.GroupVersionResource
	Namespace     string
	FieldSelector string
	LabelSelector string
}

// watchHub runs one upstream watch per feedKey, fanned out to N subscribers and
// ref-counted, with resourceVersion resume. It is bounded streaming (no per-kind
// informer cache) to suit a many-connection gateway. Close cancels ctx to unblock
// every upstream watch deterministically.
type watchHub struct {
	s      *Session
	ctx    context.Context
	cancel context.CancelFunc

	watchFn  func(ctx context.Context, key feedKey, opts metav1.ListOptions) (watch.Interface, error)
	listRVFn func(ctx context.Context, key feedKey) (string, error)

	mu    sync.Mutex
	feeds map[feedKey]*feed
}

func newWatchHub(s *Session) *watchHub {
	ctx, cancel := context.WithCancel(context.Background())
	h := &watchHub{s: s, ctx: ctx, cancel: cancel, feeds: map[feedKey]*feed{}}
	h.watchFn = h.dynamicWatch
	h.listRVFn = h.dynamicListRV
	return h
}

// dynamicListRV reads the collection's current resourceVersion with a one-item
// list, so a watch can start there instead of replaying every object as ADDED.
func (h *watchHub) dynamicListRV(ctx context.Context, key feedKey) (string, error) {
	ri := h.s.Dynamic().Resource(key.GVR)
	opts := metav1.ListOptions{FieldSelector: key.FieldSelector, LabelSelector: key.LabelSelector, Limit: 1}
	if key.Namespace != "" {
		list, err := ri.Namespace(key.Namespace).List(ctx, opts)
		if err != nil {
			return "", err
		}
		return list.GetResourceVersion(), nil
	}
	list, err := ri.List(ctx, opts)
	if err != nil {
		return "", err
	}
	return list.GetResourceVersion(), nil
}

func (h *watchHub) dynamicWatch(ctx context.Context, key feedKey, opts metav1.ListOptions) (watch.Interface, error) {
	ri := h.s.Dynamic().Resource(key.GVR)
	if key.Namespace != "" {
		return ri.Namespace(key.Namespace).Watch(ctx, opts)
	}
	return ri.Watch(ctx, opts)
}

func (h *watchHub) Close() {
	if h == nil {
		return
	}
	h.cancel()
}

// Subscribe attaches to key's feed, starting the upstream watch on the first
// subscriber and stopping it when the last unsubscribe runs.
func (h *watchHub) Subscribe(key feedKey) (<-chan watch.Event, func()) {
	h.mu.Lock()
	f := h.feeds[key]
	started := f != nil
	if !started {
		f = newFeed(h, key)
		h.feeds[key] = f
	}
	// The first subscriber joins before the feed runs, so it hears the
	// outcome of the feed's first list.
	ch, id := f.add()
	if !started {
		plugin.Go("kubernetes watch feed", func() {
			defer h.retire(f)
			f.run()
		})
	}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if f.remove(id) == 0 {
			f.stop()
			if h.feeds[key] == f {
				delete(h.feeds, key)
			}
		}
	}
}

// retire ends a feed whose run returned, even by a recovered panic: its
// subscribers are closed so they relist, and the next Subscribe starts a
// fresh feed instead of joining a dead one.
func (h *watchHub) retire(f *feed) {
	h.mu.Lock()
	if h.feeds[f.key] == f {
		delete(h.feeds, f.key)
	}
	h.mu.Unlock()
	f.stop()
	f.closeAll()
}

const watchFeedBuffer = 128

// watchSynced tells a subscriber the feed's watch is established: every change
// from here on reaches it, so a list taken now is a safe base.
const watchSynced watch.EventType = "SYNCED"

type feed struct {
	hub    *watchHub
	key    feedKey
	ctx    context.Context
	cancel context.CancelFunc

	mu   sync.Mutex
	subs map[int]chan watch.Event
	seq  int
	live bool
}

func newFeed(h *watchHub, key feedKey) *feed {
	ctx, cancel := context.WithCancel(h.ctx)
	return &feed{hub: h, key: key, ctx: ctx, cancel: cancel, subs: map[int]chan watch.Event{}}
}

func (f *feed) add() (<-chan watch.Event, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.seq
	f.seq++
	ch := make(chan watch.Event, watchFeedBuffer)
	if f.live {
		ch <- watch.Event{Type: watchSynced}
	}
	f.subs[id] = ch
	return ch, id
}

// remove drops a subscriber and returns the remaining count; the caller holds
// hub.mu so the count→stop decision can't race a new subscriber.
func (f *feed) remove(id int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ch, ok := f.subs[id]; ok {
		delete(f.subs, id)
		close(ch)
	}
	return len(f.subs)
}

func (f *feed) stop() { f.cancel() }

// markLive announces an established watch to every subscriber that joined
// while the feed had none; resuming from the last version keeps it live.
func (f *feed) markLive() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.live {
		return
	}
	f.live = true
	f.sendLocked(watch.Event{Type: watchSynced})
}

// broadcast never blocks the shared upstream. A subscriber too slow to keep up
// is cut off rather than silently losing events: a lost delete would leave a
// row that no later event removes, while a closed stream makes the client
// reconnect and relist.
func (f *feed) broadcast(ev watch.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sendLocked(ev)
}

func (f *feed) sendLocked(ev watch.Event) {
	for id, ch := range f.subs {
		select {
		case ch <- ev:
		default:
			delete(f.subs, id)
			close(ch)
		}
	}
}

// closeAll ends every subscriber's stream so each reconnects and relists; used
// when the feed lost its place and can't deliver the events in between.
func (f *feed) closeAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.live = false
	for id, ch := range f.subs {
		delete(f.subs, id)
		close(ch)
	}
}

// run starts the upstream watch from a listed resourceVersion (an empty one
// would replay every object as ADDED and overrun subscribers) and resumes from
// the last seen one across the apiserver's periodic closes. Subscribers hear
// watchSynced once the watch is up. When the feed can't establish or loses its
// place (listing fails, the version expires) they are closed to relist.
func (f *feed) run() {
	var lastRV string
	backoff := 250 * time.Millisecond
	for {
		if f.ctx.Err() != nil {
			return
		}
		if lastRV == "" {
			rv, err := f.hub.listRVFn(f.ctx, f.key)
			if err != nil {
				// Starting later would silently skip whatever changes meanwhile.
				f.closeAll()
				if !f.sleep(backoff) {
					return
				}
				backoff = nextBackoff(backoff)
				continue
			}
			lastRV = rv
		}
		w, err := f.hub.watchFn(f.ctx, f.key, metav1.ListOptions{
			FieldSelector:       f.key.FieldSelector,
			LabelSelector:       f.key.LabelSelector,
			ResourceVersion:     lastRV,
			AllowWatchBookmarks: true,
		})
		if err != nil {
			if apierrors.IsResourceExpired(err) || apierrors.IsGone(err) {
				lastRV = ""
				f.closeAll()
				continue
			}
			if !f.sleep(backoff) {
				return
			}
			backoff = nextBackoff(backoff)
			continue
		}
		backoff = 250 * time.Millisecond
		f.markLive()
		rv, lost := f.drain(w, lastRV)
		w.Stop()
		lastRV = rv
		if lost {
			lastRV = ""
			f.closeAll()
		}
	}
}

func (f *feed) drain(w watch.Interface, lastRV string) (string, bool) {
	for {
		select {
		case <-f.ctx.Done():
			return lastRV, false
		case ev, ok := <-w.ResultChan():
			if !ok {
				return lastRV, false
			}
			if ev.Type == watch.Error {
				return lastRV, true
			}
			if rv := resourceVersionOf(ev.Object); rv != "" {
				lastRV = rv
			}
			if ev.Type == watch.Bookmark {
				continue
			}
			f.broadcast(ev)
		}
	}
}

func (f *feed) sleep(d time.Duration) bool {
	select {
	case <-f.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func nextBackoff(d time.Duration) time.Duration {
	const maxBackoff = 5 * time.Second
	if d *= 2; d > maxBackoff {
		return maxBackoff
	}
	return d
}

func resourceVersionOf(o any) string {
	accessor, err := meta.Accessor(o)
	if err != nil {
		return ""
	}
	return accessor.GetResourceVersion()
}
