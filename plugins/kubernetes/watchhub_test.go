package kubernetes

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
)

func cmObj(name, rv string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: obj{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": obj{"name": name, "namespace": "default", "resourceVersion": rv},
	}}
}

// newTestHub builds a hub whose upstream watches come from a caller-controlled
// factory, recording the resourceVersion each (re)connect resumes from.
func newTestHub(t *testing.T, factory func(rv string) watch.Interface) (*watchHub, *[]string) {
	t.Helper()
	h := &watchHub{ctx: context.Background(), feeds: map[feedKey]*feed{}}
	ctx, cancel := context.WithCancel(context.Background())
	h.ctx, h.cancel = ctx, cancel
	t.Cleanup(cancel)
	var mu sync.Mutex
	resumes := []string{}
	h.watchFn = func(_ context.Context, _ feedKey, opts metav1.ListOptions) (watch.Interface, error) {
		mu.Lock()
		resumes = append(resumes, opts.ResourceVersion)
		mu.Unlock()
		return factory(opts.ResourceVersion), nil
	}
	h.listRVFn = func(context.Context, feedKey) (string, error) { return listedRV, nil }
	return h, &resumes
}

const listedRV = "1000"

// apiserverWatch mimics the apiserver: a watch from an empty resourceVersion
// first replays every existing object as ADDED.
func apiserverWatch(existing int) func(rv string) watch.Interface {
	return func(rv string) watch.Interface {
		fw := watch.NewFakeWithChanSize(existing+8, false)
		if rv == "" {
			for i := range existing {
				fw.Add(cmObj("cm-"+strconv.Itoa(i), strconv.Itoa(i+1)))
			}
		}
		return fw
	}
}

func TestWatchHubStartsFromTheListedVersionSoASlowSubscriberSurvivesABigCollection(t *testing.T) {
	var mu sync.Mutex
	starts := []string{}
	replay := apiserverWatch(1000)
	h, _ := newTestHub(t, func(rv string) watch.Interface {
		mu.Lock()
		starts = append(starts, rv)
		mu.Unlock()
		return replay(rv)
	})
	key := feedKey{GVR: schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}}

	ch, cancel := subscribeLive(t, h, key)
	defer cancel()

	received := 0
	deadline := time.After(500 * time.Millisecond)
	for done := false; !done; {
		select {
		case _, ok := <-ch:
			if !ok {
				t.Fatalf("slow subscriber was cut off after %d events", received)
			}
			received++
			time.Sleep(time.Millisecond)
		case <-deadline:
			done = true
		}
	}
	if received != 0 {
		t.Fatalf("subscriber got %d replayed events, want none", received)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(starts) != 1 || starts[0] != listedRV {
		t.Fatalf("upstream watches started from %q, want one from the listed version %q", starts, listedRV)
	}
}

func TestWatchHubClosesSubscribersWhenItsVersionExpires(t *testing.T) {
	var mu sync.Mutex
	watchers := []*watch.FakeWatcher{}
	replay := apiserverWatch(1000)
	h, resumes := newTestHub(t, func(rv string) watch.Interface {
		fw := replay(rv).(*watch.FakeWatcher)
		mu.Lock()
		watchers = append(watchers, fw)
		mu.Unlock()
		return fw
	})
	key := feedKey{GVR: schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}}

	ch, cancel := h.Subscribe(key)
	defer cancel()
	waitUntil(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(watchers) == 1 })
	mu.Lock()
	first := watchers[0]
	mu.Unlock()
	awaitSynced(t, ch)
	first.Error(&metav1.Status{Status: metav1.StatusFailure, Code: 410, Reason: metav1.StatusReasonExpired})

	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("subscriber got an event after its feed lost its place, want its stream closed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("subscriber stream stayed open after the feed's version expired")
	}
	waitUntil(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(watchers) == 2 })
	if got := *resumes; got[1] != listedRV {
		t.Fatalf("feed restarted from %q, want the listed version %q", got[1], listedRV)
	}
}

// A feed that can't list where to start must not start later at a newer
// version: whatever changed in between would never reach its subscribers.
func TestWatchHubClosesSubscribersWhenItCannotListWhereToStart(t *testing.T) {
	fw := watch.NewFakeWithChanSize(8, false)
	h, resumes := newTestHub(t, func(string) watch.Interface { return fw })
	var mu sync.Mutex
	lists := 0
	h.listRVFn = func(context.Context, feedKey) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		lists++
		if lists == 1 {
			return "", errors.New("apiserver unavailable")
		}
		return listedRV, nil
	}
	key := feedKey{GVR: schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}}

	early, cancelEarly := h.Subscribe(key)
	defer cancelEarly()
	select {
	case ev, ok := <-early:
		if ok {
			t.Fatalf("subscriber got %v while its feed had no watch, want its stream closed", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("subscriber stayed open while its feed backed off, so a change in the gap would be lost silently")
	}

	ch, cancel := subscribeLive(t, h, key)
	defer cancel()
	if got := *resumes; len(got) != 1 || got[0] != listedRV {
		t.Fatalf("watches started from %q, want one from the listed version", got)
	}
	fw.Modify(cmObj("cfg", "1001"))
	if ev := <-ch; ev.Type != watch.Modified {
		t.Fatalf("got %v after the synced announcement, want the change", ev.Type)
	}
}

// A subscriber that joins a live feed hears synced at once, not after the
// next change.
func TestWatchHubAnnouncesSyncedToALateJoiner(t *testing.T) {
	fw := watch.NewFakeWithChanSize(8, false)
	h, _ := newTestHub(t, func(string) watch.Interface { return fw })
	key := feedKey{GVR: schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}}

	_, cancelFirst := subscribeLive(t, h, key)
	defer cancelFirst()
	late, cancelLate := h.Subscribe(key)
	defer cancelLate()
	awaitSynced(t, late)
	select {
	case ev := <-late:
		t.Fatalf("late joiner got a second %v", ev.Type)
	case <-time.After(50 * time.Millisecond):
	}
}

// subscribeLive subscribes and consumes the feed's synced announcement, so the
// test reads only the changes that follow.
func subscribeLive(t *testing.T, h *watchHub, key feedKey) (<-chan watch.Event, func()) {
	t.Helper()
	ch, cancel := h.Subscribe(key)
	awaitSynced(t, ch)
	return ch, cancel
}

func awaitSynced(t *testing.T, ch <-chan watch.Event) {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok || ev.Type != watchSynced {
			t.Fatalf("first event %v (open=%v), want the synced announcement", ev.Type, ok)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no synced announcement once the feed's watch started")
	}
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWatchHubFanOut(t *testing.T) {
	fw := watch.NewFakeWithChanSize(8, false)
	h, _ := newTestHub(t, func(string) watch.Interface { return fw })
	key := feedKey{GVR: schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}, Namespace: "default"}

	a, cancelA := subscribeLive(t, h, key)
	b, cancelB := subscribeLive(t, h, key)
	defer cancelA()
	defer cancelB()

	fw.Modify(cmObj("cfg", "2"))
	for i, ch := range []<-chan watch.Event{a, b} {
		select {
		case ev := <-ch:
			if ev.Type != watch.Modified {
				t.Fatalf("sub %d got %s", i, ev.Type)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("sub %d received no event (fan-out broken)", i)
		}
	}
}

func TestWatchHubCutsOffASubscriberThatFallsBehind(t *testing.T) {
	fw := watch.NewFakeWithChanSize(watchFeedBuffer+1, false)
	h, _ := newTestHub(t, func(string) watch.Interface { return fw })
	key := feedKey{GVR: schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}, Namespace: "default"}

	slow, cancelSlow := subscribeLive(t, h, key)
	defer cancelSlow()
	fast, cancelFast := subscribeLive(t, h, key)
	defer cancelFast()

	drain := func(n int) {
		t.Helper()
		for i := range n {
			select {
			case _, ok := <-fast:
				if !ok {
					t.Fatalf("a subscriber that keeps up was cut off after %d events", i)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("fast subscriber got %d of %d events", i, n)
			}
		}
	}
	for i := range watchFeedBuffer {
		fw.Delete(cmObj("cfg", strconv.Itoa(i+1)))
	}
	drain(watchFeedBuffer)
	fw.Delete(cmObj("cfg", strconv.Itoa(watchFeedBuffer+1)))
	drain(1)

	n := 0
	for range slow {
		n++
	}
	if n != watchFeedBuffer {
		t.Fatalf("slow subscriber read %d events before its stream ended, want the %d it had buffered", n, watchFeedBuffer)
	}
}

func TestWatchHubRefcountStopsUpstream(t *testing.T) {
	stopped := make(chan struct{})
	fw := watch.NewFakeWithChanSize(1, false)
	h, _ := newTestHub(t, func(string) watch.Interface { return fw })
	key := feedKey{GVR: schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}}

	_, cancel1 := h.Subscribe(key)
	_, cancel2 := h.Subscribe(key)
	h.mu.Lock()
	if len(h.feeds) != 1 {
		h.mu.Unlock()
		t.Fatal("two subscribers should share one feed")
	}
	f := h.feeds[key]
	h.mu.Unlock()
	go func() { <-f.ctx.Done(); close(stopped) }()

	cancel1()
	select {
	case <-stopped:
		t.Fatal("feed stopped while a subscriber remained")
	case <-time.After(100 * time.Millisecond):
	}
	cancel2()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("feed did not stop after the last subscriber left")
	}
	h.mu.Lock()
	if len(h.feeds) != 0 {
		t.Fatal("feed not removed from hub after last unsubscribe")
	}
	h.mu.Unlock()
}

// TestWatchHubResumesResourceVersion proves a transient watch close re-establishes
// from the last seen resourceVersion (no gap), and bookmark events advance it.
func TestWatchHubResumesResourceVersion(t *testing.T) {
	var mu sync.Mutex
	watchers := []*watch.FakeWatcher{}
	factory := func(string) watch.Interface {
		fw := watch.NewFakeWithChanSize(8, false)
		mu.Lock()
		watchers = append(watchers, fw)
		mu.Unlock()
		return fw
	}
	h, resumes := newTestHub(t, factory)
	key := feedKey{GVR: schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}}

	ch, cancel := subscribeLive(t, h, key)
	defer cancel()

	waitFor := func(n int) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			mu.Lock()
			got := len(watchers)
			mu.Unlock()
			if got >= n {
				return
			}
			select {
			case <-deadline:
				t.Fatalf("expected %d upstream watch(es)", n)
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	waitFor(1)
	mu.Lock()
	first := watchers[0]
	mu.Unlock()
	first.Modify(cmObj("cfg", "5")) // advance RV to 5
	<-ch
	// A bookmark advances RV without emitting a row event.
	first.Action(watch.Bookmark, cmObj("cfg", "7"))
	time.Sleep(50 * time.Millisecond)
	first.Stop() // transient close → run() must reconnect from RV 7

	waitFor(2)
	if last := (*resumes)[len(*resumes)-1]; last != "7" {
		t.Fatalf("reconnect resumed from RV %q, want 7", last)
	}
}

// A feed whose upstream panics must not look alive: its subscribers are
// closed so they relist, and the next subscriber gets a fresh, working feed.
func TestWatchHubRetiresAFeedThatPanicked(t *testing.T) {
	fw := watch.NewFakeWithChanSize(8, false)
	h, _ := newTestHub(t, func(string) watch.Interface { return fw })
	var mu sync.Mutex
	lists := 0
	h.listRVFn = func(context.Context, feedKey) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		lists++
		if lists == 1 {
			panic("decoder broke")
		}
		return listedRV, nil
	}
	key := feedKey{GVR: schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}}

	early, cancelEarly := h.Subscribe(key)
	defer cancelEarly()
	select {
	case ev, ok := <-early:
		if ok {
			t.Fatalf("subscriber got %v from a feed that panicked, want its stream closed", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the feed panicked but its subscriber was never closed, so it would never relist")
	}

	ch, cancel := subscribeLive(t, h, key)
	defer cancel()
	fw.Modify(cmObj("cfg", "1001"))
	if ev := <-ch; ev.Type != watch.Modified {
		t.Fatalf("got %v from the fresh feed, want the change", ev.Type)
	}
	cancelEarly()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.feeds[key] == nil {
		t.Fatal("the dead feed's late unsubscribe removed the fresh feed from the hub")
	}
}
