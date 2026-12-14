package rdp

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/x90skysn3k/grdp/protocol/pdu"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// resizeSettle is how long the panel size must stay put before the desktop is
// redialed (noVNC already waits for its resize observer to settle), and
// resizeGap the least time between two redials: each one is a full logon on
// the target.
const (
	resizeSettle = time.Second
	resizeGap    = 3 * time.Second
	// relockWait bounds the wait for a resize logon's first picture.
	relockWait = 3 * time.Second
)

type rdpDialer func(ctx context.Context, o rdpOptions, h rdpHandlers) (inputClient, error)

func dialClient(ctx context.Context, o rdpOptions, h rdpHandlers) (inputClient, error) {
	c, err := dialRDP(ctx, o, h)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// desktop owns the RDP connection behind one browser stream. grdp has no
// display-control channel, so a resize request reconnects at the new size,
// which RDP servers treat as a reconnect to the same logon session; the
// browser keeps its socket and just receives the new desktop size.
type desktop struct {
	ctx      context.Context
	opts     rdpOptions
	fb       *rfb.FramebufferServer
	pointer  func(*rfb.Cursor)
	dial     rdpDialer
	upstream chan error
	settle   time.Duration
	gap      time.Duration
	// onRedial reports each resize logon, for the audit log.
	onRedial func(width, height int, err error)
	lastDial time.Time
	wantAt   time.Time

	mu       sync.Mutex
	client   inputClient
	gen      uint64
	resizing bool
	lostErr  error
	want     [2]int
	timer    *time.Timer
	closed   bool
	// Lock keys (TS_SYNC_*) the user toggled, carried to a resize logon.
	locks uint32
	// pictured closes when the logon of generation pictGen shows its first
	// picture.
	pictured chan struct{}
	pictGen  uint64
	// The redial in flight: its generation, its size, and whether its first
	// picture already switched the framebuffer to that size.
	pendingGen  uint64
	pendingSize [2]int
	switched    bool
	// clip is the browser's clipboard text, offered again to a resize logon.
	clip *string
}

// clipboardClient is a connection that carries the clipboard.
type clipboardClient interface {
	setClipboard(text string)
}

// inputClient is the live RDP connection as the desktop uses it.
type inputClient interface {
	inputSender
	Close()
}

func newDesktop(ctx context.Context, opts rdpOptions, fb *rfb.FramebufferServer, dial rdpDialer) *desktop {
	return &desktop{ctx: ctx, opts: opts, fb: fb, pointer: fb.SetCursor, dial: dial, upstream: make(chan error, 1), settle: resizeSettle, gap: resizeGap}
}

// start dials the first connection at the configured size.
func (d *desktop) start() error {
	// The generation is set before dialling: the server may paint before the
	// dial returns, and a picture dropped then never comes back from a
	// server that only sends changes (FreeRDP shadow).
	d.mu.Lock()
	d.gen = 1
	d.mu.Unlock()
	c, err := d.dial(d.ctx, d.opts, d.handlers(1))
	if err != nil {
		return err
	}
	resetKeyboard(c, 0)
	d.mu.Lock()
	d.client = c
	d.mu.Unlock()
	return nil
}

func (d *desktop) handlers(gen uint64) rdpHandlers {
	// A logon's pointer can arrive before its first picture, while the
	// previous logon still owns the screen: it is held until this one paints.
	var heldMu sync.Mutex
	var held *rfb.Cursor
	holding := false
	return rdpHandlers{
		cursor: func(c *rfb.Cursor) {
			if d.current(gen) {
				d.pointer(c)
				return
			}
			heldMu.Lock()
			held, holding = c, true
			heldMu.Unlock()
		},
		bitmap: func(rects []pdu.BitmapData) {
			if !d.paints(gen) {
				return
			}
			heldMu.Lock()
			if holding {
				d.pointer(held)
				held, holding = nil, false
			}
			heldMu.Unlock()
			for i := range rects {
				pushBitmap(d.fb, &rects[i])
			}
		},
		closed: func(e error) { d.lost(gen, e) },
		clipboard: func(text string) {
			if !d.opts.viewOnly && d.current(gen) {
				d.fb.SetRemoteClipboard(text)
			}
		},
	}
}

// current reports whether gen is the connection the browser sees.
func (d *desktop) current(gen uint64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return gen == d.pendingGen && d.switched || gen == d.gen && !d.switched
}

// ClientCutText offers the browser's clipboard text to the remote.
func (d *desktop) ClientCutText(text string) {
	d.mu.Lock()
	d.clip = &text
	c := d.client
	d.mu.Unlock()
	if cc, ok := c.(clipboardClient); ok {
		cc.setClipboard(text)
	}
}

// paints reports whether a connection's pictures reach the browser. A redial
// takes over the framebuffer with its first picture, which an RDP server sends
// as soon as the logon completes; from then on the old connection is ignored.
func (d *desktop) paints(gen uint64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if gen == d.pictGen && d.pictured != nil {
		close(d.pictured)
		d.pictured = nil
	}
	if gen != 0 && gen == d.pendingGen {
		if !d.switched {
			d.switched = true
			d.fb.Resize(d.pendingSize[0], d.pendingSize[1], true)
		}
		return true
	}
	return gen == d.gen && !d.switched
}

// lost reports an upstream end, unless it comes from a connection that was
// already replaced, or from the one being replaced while the redial runs.
func (d *desktop) lost(gen uint64, e error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if gen != d.gen {
		return
	}
	if d.resizing {
		d.lostErr = e
		return
	}
	trySend(d.upstream, e)
}

func (d *desktop) send(kind uint16, events ...pdu.InputEventsInterface) {
	d.mu.Lock()
	for _, ev := range events {
		if key, ok := ev.(*pdu.ScancodeKeyEvent); ok {
			d.locks ^= lockFlag(key)
		}
	}
	c := d.client
	d.mu.Unlock()
	if c != nil {
		c.send(kind, events...)
	}
}

// RequestResize records the browser's wanted size and redials once it settles.
func (d *desktop) RequestResize(width, height int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	d.want = [2]int{width, height}
	d.wantAt = time.Now()
	if d.timer == nil {
		d.timer = time.AfterFunc(d.settle, plugin.Guard("rdp resize", d.applyResize))
		return
	}
	d.timer.Reset(d.settle)
}

func (d *desktop) applyResize() {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	if d.resizing {
		d.timer.Reset(d.settle)
		d.mu.Unlock()
		return
	}
	// Redial only at a size that has held still for the whole settle time,
	// however the gap wait and the size changes interleave.
	if wait := max(d.gap-time.Since(d.lastDial), d.settle-time.Since(d.wantAt)); wait > 0 {
		d.timer.Reset(wait)
		d.mu.Unlock()
		return
	}
	w, h := d.want[0], d.want[1]
	cw, ch := d.fb.Size()
	if cw == w && ch == h {
		d.mu.Unlock()
		d.fb.Resize(w, h, true)
		return
	}
	d.resizing = true
	d.lastDial = time.Now()
	gen := d.gen + 1
	d.pendingGen, d.pendingSize, d.switched = gen, [2]int{w, h}, false
	pictured := make(chan struct{})
	d.pictured, d.pictGen = pictured, gen
	d.mu.Unlock()

	opts := d.opts
	opts.width, opts.height = sessionSize(w, h)
	c, err := d.dial(d.ctx, opts, d.handlers(gen))
	if d.onRedial != nil {
		d.onRedial(opts.width, opts.height, err)
	}

	d.mu.Lock()
	d.resizing = false
	lostErr := d.lostErr
	switched := d.switched
	d.lostErr, d.pendingGen, d.switched = nil, 0, false
	if err != nil || d.closed {
		if lostErr != nil && !d.closed {
			trySend(d.upstream, lostErr)
		}
		d.mu.Unlock()
		if c != nil {
			c.Close()
		}
		if switched {
			d.fb.Resize(cw, ch, false)
		}
		d.fb.RejectResize()
		return
	}
	old := d.client
	d.client, d.gen = c, gen
	locks, clip := d.locks, d.clip
	d.mu.Unlock()
	resetKeyboard(c, locks)
	if cc, ok := c.(clipboardClient); ok && clip != nil {
		cc.setClipboard(*clip)
	}
	if old != nil {
		old.Close()
	}
	if !switched {
		d.fb.Resize(w, h, true)
	}
	plugin.Go("rdp lock-key restore", func() { d.relock(c, gen, pictured) })
}

// relock gives the new logon the lock keys the user had on once it shows its
// desktop: a server still attaching the logon to the session (xrdp) drops a
// synchronize sent as the connection opens.
func (d *desktop) relock(c inputClient, gen uint64, pictured <-chan struct{}) {
	select {
	case <-pictured:
	case <-time.After(relockWait):
	case <-d.ctx.Done():
		return
	}
	d.mu.Lock()
	current, locks := d.gen == gen && !d.closed, d.locks
	d.mu.Unlock()
	if current {
		c.send(pdu.INPUT_EVENT_SYNC, &pdu.SynchronizeEvent{ToggleFlags: locks})
	}
}

// sessionSize rounds the width up to a multiple of four, which every RDP
// server accepts; the extra columns fall outside the browser's framebuffer.
func sessionSize(w, h int) (int, int) {
	return (w + 3) &^ 3, h
}

// close ends the desktop and its connection; a redial still in flight closes
// its result.
func (d *desktop) close() {
	d.mu.Lock()
	d.closed = true
	if d.timer != nil {
		d.timer.Stop()
	}
	c := d.client
	d.client = nil
	d.gen++
	d.mu.Unlock()
	if c != nil {
		resetKeyboard(c, 0)
		c.Close()
	}
}

// wait blocks until the browser leaves, the framebuffer server stops, or the
// upstream session ends.
func (d *desktop) wait(served <-chan error) error {
	select {
	case <-d.ctx.Done():
		return nil
	case err := <-served:
		return err
	case err := <-d.upstream:
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
}
