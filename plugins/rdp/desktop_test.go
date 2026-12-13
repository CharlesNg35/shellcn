package rdp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/x90skysn3k/grdp/protocol/pdu"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
)

type fakeClient struct {
	mu     sync.Mutex
	size   [2]int
	sent   int
	closed bool
	syncs  []uint32
	clip   []string
	// deaf models a server still attaching the logon to its session: input
	// sent before then is lost.
	deaf bool
}

func (f *fakeClient) hear() {
	f.mu.Lock()
	f.deaf = false
	f.mu.Unlock()
}

func (f *fakeClient) send(_ uint16, events ...pdu.InputEventsInterface) {
	f.mu.Lock()
	f.sent++
	if f.deaf {
		f.mu.Unlock()
		return
	}
	for _, ev := range events {
		if sync, ok := ev.(*pdu.SynchronizeEvent); ok {
			f.syncs = append(f.syncs, sync.ToggleFlags)
		}
	}
	f.mu.Unlock()
}

func (f *fakeClient) setClipboard(text string) {
	f.mu.Lock()
	f.clip = append(f.clip, text)
	f.mu.Unlock()
}

func (f *fakeClient) clipboard() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.clip)
}

func (f *fakeClient) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

func (f *fakeClient) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

type fakeDialer struct {
	mu       sync.Mutex
	clients  []*fakeClient
	handlers []rdpHandlers
	fail     error
	block    chan struct{}
	// deaf makes new clients deaf until hear.
	deaf bool
}

func (f *fakeDialer) dial(_ context.Context, o rdpOptions, h rdpHandlers) (inputClient, error) {
	f.mu.Lock()
	block, fail, deaf := f.block, f.fail, f.deaf
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	if fail != nil {
		return nil, fail
	}
	c := &fakeClient{size: [2]int{o.width, o.height}, deaf: deaf}
	f.mu.Lock()
	f.clients = append(f.clients, c)
	f.handlers = append(f.handlers, h)
	f.mu.Unlock()
	return c, nil
}

func (f *fakeDialer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.clients)
}

func (f *fakeDialer) client(i int) (*fakeClient, rdpHandlers) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clients[i], f.handlers[i]
}

func (d *desktop) pendingGenForTest() uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pendingGen
}

func newTestDesktop(t *testing.T) (*desktop, *fakeDialer, *rfb.FramebufferServer) {
	t.Helper()
	fb := rfb.NewFramebufferServer(nil, 1280, 800)
	dialer := &fakeDialer{}
	d := newDesktop(context.Background(), rdpOptions{width: 1280, height: 800}, fb, dialer.dial)
	d.settle = 10 * time.Millisecond
	d.gap = 0
	if err := d.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.close)
	return d, dialer, fb
}

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestResizeRedialsOnceAtTheSettledSize(t *testing.T) {
	d, dialer, fb := newTestDesktop(t)
	d.RequestResize(1000, 700)
	d.RequestResize(1100, 701)
	d.RequestResize(1203, 755)
	eventually(t, func() bool { w, _ := fb.Size(); return w == 1203 })

	if n := dialer.count(); n != 2 {
		t.Fatalf("dials = %d, want the first connect plus one redial", n)
	}
	first, _ := dialer.client(0)
	second, _ := dialer.client(1)
	if !first.isClosed() {
		t.Fatal("the replaced connection must be closed")
	}
	if second.size != [2]int{1204, 755} {
		t.Fatalf("redial size = %v, want the width rounded up to a multiple of 4", second.size)
	}
	if w, h := fb.Size(); w != 1203 || h != 755 {
		t.Fatalf("framebuffer = %dx%d, want exactly the panel size", w, h)
	}
	before, oldBefore := second.sent, first.sent
	d.send(pdu.INPUT_EVENT_MOUSE)
	if second.sent != before+1 || first.sent != oldBefore {
		t.Fatal("input must go to the new connection")
	}
}

func TestReplacedConnectionCannotEndOrPaintTheStream(t *testing.T) {
	d, dialer, fb := newTestDesktop(t)
	d.RequestResize(1000, 700)
	eventually(t, func() bool { w, _ := fb.Size(); return w == 1000 })

	_, old := dialer.client(0)
	old.closed(errors.New("logged on elsewhere"))
	select {
	case err := <-d.upstream:
		t.Fatalf("stale close ended the stream: %v", err)
	default:
	}
	_, current := dialer.client(1)
	gone := errors.New("gone")
	current.closed(gone)
	select {
	case err := <-d.upstream:
		if !errors.Is(err, gone) {
			t.Fatalf("stream ended with %v, want the live connection's close", err)
		}
	default:
		t.Fatal("the live connection's close must end the stream")
	}
}

func TestFailedRedialKeepsTheSessionAndReportsALossDuringIt(t *testing.T) {
	d, dialer, fb := newTestDesktop(t)
	dialer.mu.Lock()
	dialer.block = make(chan struct{})
	dialer.fail = errors.New("logon refused")
	dialer.mu.Unlock()

	d.RequestResize(1000, 700)
	eventually(t, func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.resizing })
	_, live := dialer.client(0)
	live.closed(errors.New("kicked by the new logon"))
	select {
	case err := <-d.upstream:
		t.Fatalf("a close during the redial must wait for its outcome: %v", err)
	default:
	}
	close(dialer.block)
	eventually(t, func() bool { return len(d.upstream) == 1 })
	if w, _ := fb.Size(); w != 1280 {
		t.Fatalf("a failed redial changed the size to %d", w)
	}
}

func TestCloseStopsAPendingResize(t *testing.T) {
	d, dialer, _ := newTestDesktop(t)
	d.settle = 50 * time.Millisecond
	d.RequestResize(1000, 700)
	d.close()
	time.Sleep(100 * time.Millisecond)
	if n := dialer.count(); n != 1 {
		t.Fatalf("dials after close = %d", n)
	}
	first, _ := dialer.client(0)
	if !first.isClosed() {
		t.Fatal("close must end the connection")
	}
}

func TestRedialTakesOverWithItsFirstPicture(t *testing.T) {
	d, dialer, fb := newTestDesktop(t)
	release := make(chan struct{})
	dialer.mu.Lock()
	dialer.block = release
	dialer.mu.Unlock()
	d.RequestResize(1000, 700)
	eventually(t, func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.resizing })

	next := d.handlers(d.pendingGenForTest())
	next.bitmap(nil)
	if w, h := fb.Size(); w != 1000 || h != 700 {
		t.Fatalf("first picture of the redial left the size at %dx%d", w, h)
	}
	if d.paints(1) {
		t.Fatal("the replaced connection must stop painting once the redial paints")
	}
	close(release)
	eventually(t, func() bool { return dialer.count() == 2 })
	eventually(t, func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.gen == 2 })
	if !d.paints(2) {
		t.Fatal("the new connection must paint")
	}
}

func TestRedialsAreSpacedAndEachIsAudited(t *testing.T) {
	d, dialer, fb := newTestDesktop(t)
	var mu sync.Mutex
	var audited []string
	d.onRedial = func(w, h int, err error) {
		mu.Lock()
		audited = append(audited, fmt.Sprintf("%dx%d %v", w, h, err))
		mu.Unlock()
	}
	d.gap = 300 * time.Millisecond
	start := time.Now()
	d.RequestResize(1000, 700)
	eventually(t, func() bool { w, _ := fb.Size(); return w == 1000 })
	d.RequestResize(1100, 700)
	eventually(t, func() bool { w, _ := fb.Size(); return w == 1100 })
	if elapsed := time.Since(start); elapsed < d.gap {
		t.Fatalf("second redial after %v, want at least %v after the first", elapsed, d.gap)
	}
	if n := dialer.count(); n != 3 {
		t.Fatalf("dials = %d, want the connect plus two redials", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"1000x700 <nil>", "1100x700 <nil>"}; !slices.Equal(audited, want) {
		t.Fatalf("audited = %v, want %v", audited, want)
	}
}

func TestRedialKeepsTheLockKeysOnceTheLogonShowsItsDesktop(t *testing.T) {
	d, dialer, fb := newTestDesktop(t)
	d.send(pdu.INPUT_EVENT_SCANCODE, &pdu.ScancodeKeyEvent{KeyCode: 0x3a})
	d.send(pdu.INPUT_EVENT_SCANCODE, &pdu.ScancodeKeyEvent{KeyCode: 0x3a, KeyboardFlags: pdu.KBDFLAGS_RELEASE})
	d.send(pdu.INPUT_EVENT_SCANCODE, &pdu.ScancodeKeyEvent{KeyCode: 0x45})
	dialer.mu.Lock()
	dialer.deaf = true
	dialer.mu.Unlock()
	d.RequestResize(1000, 700)
	eventually(t, func() bool { w, _ := fb.Size(); return w == 1000 })
	eventually(t, func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.gen == 2 })

	second, h := dialer.client(1)
	second.hear()
	h.bitmap(nil)
	eventually(t, func() bool {
		second.mu.Lock()
		defer second.mu.Unlock()
		return len(second.syncs) > 0
	})
	second.mu.Lock()
	defer second.mu.Unlock()
	if second.syncs[0] != syncCapsLock|syncNumLock {
		t.Fatalf("syncs = %v, want Caps Lock and Num Lock kept on", second.syncs)
	}
}

func TestAPictureSentBeforeTheDialReturnsIsShown(t *testing.T) {
	fb := rfb.NewFramebufferServer(nil, 1280, 800)
	var d *desktop
	var painted bool
	d = newDesktop(context.Background(), rdpOptions{width: 1280, height: 800}, fb, func(_ context.Context, o rdpOptions, _ rdpHandlers) (inputClient, error) {
		// The server paints as soon as the logon is ready, before the
		// dial has returned to the desktop.
		painted = d.paints(1)
		return &fakeClient{size: [2]int{o.width, o.height}}, nil
	})
	if err := d.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.close)
	if !painted {
		t.Fatal("a picture sent before the dial returned must be shown")
	}
}

func TestADragRedialsOnlyAtTheSizeItEndsOn(t *testing.T) {
	d, dialer, fb := newTestDesktop(t)
	d.settle = 60 * time.Millisecond
	d.gap = 150 * time.Millisecond
	d.RequestResize(1000, 700)
	eventually(t, func() bool { w, _ := fb.Size(); return w == 1000 })
	time.Sleep(d.gap)
	// The debounce timer can fire just as a drag step lands: its callback then
	// runs right after the step, with the gap long over.
	for w := 1010; w <= 1100; w += 10 {
		d.RequestResize(w, 700)
		if w == 1010 {
			d.applyResize()
		}
		time.Sleep(20 * time.Millisecond)
	}
	eventually(t, func() bool { w, _ := fb.Size(); return w == 1100 })
	time.Sleep(300 * time.Millisecond)
	if n := dialer.count(); n != 3 {
		t.Fatalf("dials = %d, want the connect, the first resize and one at the final size", n)
	}
	last, _ := dialer.client(2)
	if last.size != [2]int{1100, 700} {
		t.Fatalf("last redial at %v, want the size the drag ended on", last.size)
	}
}

func TestBrowserClipboardReachesTheRemoteAndSurvivesAResizeLogon(t *testing.T) {
	d, dialer, fb := newTestDesktop(t)
	d.settle, d.gap = 10*time.Millisecond, 10*time.Millisecond
	d.ClientCutText("from the browser")
	first, _ := dialer.client(0)
	if got := first.clipboard(); !slices.Equal(got, []string{"from the browser"}) {
		t.Fatalf("first logon clipboard = %q", got)
	}
	d.RequestResize(1000, 700)
	eventually(t, func() bool { w, _ := fb.Size(); return w == 1000 })
	second, _ := dialer.client(1)
	if got := second.clipboard(); !slices.Equal(got, []string{"from the browser"}) {
		t.Fatalf("resize logon clipboard = %q, want the browser text offered again", got)
	}
}

func TestOnlyTheShownLogonOwnsTheClipboard(t *testing.T) {
	d, _, fb := newTestDesktop(t)
	if !d.current(1) {
		t.Fatal("the first logon is shown")
	}
	d.RequestResize(1000, 700)
	eventually(t, func() bool { w, _ := fb.Size(); return w == 1000 })
	if d.current(1) || !d.current(2) {
		t.Fatal("after the resize logon only generation 2 is shown, so only its copies reach the browser")
	}
}

func TestARedialsPointerWaitsForItsFirstPicture(t *testing.T) {
	d, dialer, _ := newTestDesktop(t)
	var mu sync.Mutex
	var shown *rfb.Cursor
	d.pointer = func(c *rfb.Cursor) { mu.Lock(); shown = c; mu.Unlock() }
	current := func() *rfb.Cursor { mu.Lock(); defer mu.Unlock(); return shown }
	_, first := dialer.client(0)
	beam := &rfb.Cursor{W: 1, H: 1, RGBA: []byte{0, 0, 0, 255}}
	first.cursor(beam)
	if got := current(); got != beam {
		t.Fatal("the connection on screen did not set its pointer")
	}

	release := make(chan struct{})
	dialer.mu.Lock()
	dialer.block = release
	dialer.mu.Unlock()
	d.RequestResize(1000, 700)
	eventually(t, func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.resizing })
	next := d.handlers(d.pendingGenForTest())
	next.cursor(nil)
	if got := current(); got != beam {
		t.Fatal("a redial's pointer replaced the one on screen before its first picture")
	}
	next.bitmap(nil)
	if got := current(); got != nil {
		t.Fatal("the redial's pointer was not applied with its first picture")
	}
	first.cursor(beam)
	if got := current(); got != nil {
		t.Fatal("the replaced connection still changes the pointer")
	}
	close(release)
}
