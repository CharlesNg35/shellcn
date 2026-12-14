package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// Resizer is implemented by channels whose upstream can change terminal size.
type Resizer interface {
	Resize(cols, rows int) error
}

// Terminal control frame types the terminal panel sends in-band. A frame that
// begins with 0x00 carries one of these as JSON instead of keystrokes.
const (
	TerminalControlResize = "resize"
	TerminalControlPause  = "pause"
	TerminalControlResume = "resume"
	// TerminalControlConfirm answers a TerminalBridge.Confirm dialog.
	TerminalControlConfirm = "confirm"
)

// MaxTerminalDimension caps the columns and rows a client may request.
const MaxTerminalDimension = 1000

type TerminalControl struct {
	Type  string     `json:"type"`
	Cols  int        `json:"cols,omitempty"`
	Rows  int        `json:"rows,omitempty"`
	Theme PanelTheme `json:"theme,omitempty"`
	// ID, OK and Phrase answer a confirmation: the prompt's id, whether the user
	// confirmed, and the phrase they typed.
	ID     string `json:"id,omitempty"`
	OK     bool   `json:"ok,omitempty"`
	Phrase string `json:"phrase,omitempty"`
}

// Size returns the requested terminal size clamped to 1..MaxTerminalDimension;
// ok is false when the control is not a resize or the size is not positive.
func (c TerminalControl) Size() (cols, rows int, ok bool) {
	if c.Type != TerminalControlResize || c.Cols <= 0 || c.Rows <= 0 {
		return 0, 0, false
	}
	return min(c.Cols, MaxTerminalDimension), min(c.Rows, MaxTerminalDimension), true
}

func ParseTerminalControl(frame []byte) (TerminalControl, bool) {
	var msg TerminalControl
	if json.Unmarshal(frame, &msg) != nil || msg.Type == "" {
		return TerminalControl{}, false
	}
	return msg, true
}

// ParseResizeControl decodes a terminal control frame's JSON payload (the bytes
// after the 0x00 prefix); ok is false for anything that is not a valid resize.
func ParseResizeControl(frame []byte) (cols, rows int, ok bool) {
	msg, ok := ParseTerminalControl(frame)
	if !ok {
		return 0, 0, false
	}
	return msg.Size()
}

// MaxTerminalInputBacklog bounds keystrokes the bridge holds while the upstream
// is not accepting input. Past it the bridge stops reading from the client, so
// a large paste is slowed down to the upstream's pace instead of buffered.
const MaxTerminalInputBacklog = 4 << 20

var errInputClosed = errors.New("terminal input closed")

// TerminalBridge is the browser side of an interactive terminal: it splits
// keystrokes from control frames and applies the panel's flow control, pausing
// output while the browser's terminal is still rendering a backlog. A paused
// Output blocks, so the upstream read stalls and backpressure reaches the PTY.
//
// Control frames are applied as soon as they arrive, never queued behind a
// keystroke: an upstream that echoes input (a line editor, a PTY) blocks on the
// paused output, and "resume" must still get through.
type TerminalBridge struct {
	client   ClientStream
	resize   func(cols, rows int)
	gate     flowGate
	received atomic.Int64
	confirms confirmWaiters
}

// NewTerminalBridge wires client to an upstream; resize may be nil when the
// upstream has no adjustable size. resize runs on its own goroutine and only
// the latest size is kept, so it may block (for example on a lock held by a
// paused writer) without stalling input.
func NewTerminalBridge(client ClientStream, resize func(cols, rows int)) *TerminalBridge {
	return &TerminalBridge{client: client, resize: resize}
}

// InputReceived counts the keystroke bytes read from the client so far,
// whether or not CopyInput has delivered them yet. CopyInput delivers them in
// order, so a line editor can tell what was typed before a prompt was shown
// from what was typed after.
func (b *TerminalBridge) InputReceived() int64 { return b.received.Load() }

// Output is the upstream→browser writer.
func (b *TerminalBridge) Output() io.Writer { return bridgeOutput{b} }

// CopyInput forwards keystrokes to w until the client closes, returning the
// read or write error that ended it. On a clean client EOF, keystrokes already
// read are delivered before it returns, unless the client's context ends first.
func (b *TerminalBridge) CopyInput(w io.Writer) error {
	// An upstream that echoes input blocks on paused output, so a reader waiting
	// for room in the queue must lift the pause or neither side moves again.
	queue := newInputQueue(MaxTerminalInputBacklog, b.gate.release)
	stop := context.AfterFunc(b.client.Context(), Guard("terminal input close", queue.close))
	defer stop()
	written := GoErr("terminal input", func() error { return queue.drainTo(w) })
	sizes := newLatestSize()
	if b.resize != nil {
		Go("terminal resize", func() { sizes.run(b.resize) })
	} else {
		close(sizes.stopped)
	}
	read := GoErr("terminal frames", func() error { return b.readFrames(queue, sizes) })

	select {
	case err := <-written:
		queue.close()
		b.gate.close()
		sizes.close()
		return err
	case err := <-read:
		// The client is gone, so nothing will resume output; let blocked
		// writers finish and deliver what was already typed.
		b.gate.close()
		queue.close()
		sizes.close()
		if !errors.Is(err, io.EOF) {
			return err
		}
		select {
		case werr := <-written:
			if werr != nil {
				return werr
			}
		case <-b.client.Context().Done():
			return err
		}
		select {
		case <-sizes.stopped:
		case <-b.client.Context().Done():
		}
		return err
	}
}

func (b *TerminalBridge) readFrames(queue *inputQueue, sizes *latestSize) error {
	buf := make([]byte, 32<<10)
	for {
		n, err := b.client.Read(buf)
		if n > 0 {
			frame := buf[:n]
			if len(frame) > 1 && frame[0] == 0 {
				b.control(frame[1:], sizes)
			} else if frame = b.confirms.interrupt(frame); len(frame) > 0 {
				b.received.Add(int64(len(frame)))
				if qerr := queue.push(frame); qerr != nil {
					return qerr
				}
			}
		}
		if err != nil {
			return err
		}
	}
}

func (b *TerminalBridge) control(frame []byte, sizes *latestSize) {
	msg, ok := ParseTerminalControl(frame)
	if !ok {
		return
	}
	switch msg.Type {
	case TerminalControlPause:
		b.gate.pause()
	case TerminalControlResume:
		b.gate.release()
	case TerminalControlResize:
		if cols, rows, ok := msg.Size(); ok && b.resize != nil {
			sizes.set(cols, rows)
		}
	case TerminalControlConfirm:
		b.confirms.answer(msg)
	}
}

type bridgeOutput struct{ b *TerminalBridge }

// Write fails once the client is gone, even if the pause was lifted on the
// way out: input ending releases the gate, and that must not let output
// through to a client nobody is reading.
func (o bridgeOutput) Write(p []byte) (int, error) {
	ctx := o.b.client.Context()
	if err := o.b.gate.wait(ctx); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return o.b.client.Write(p)
}

// inputQueue hands keystrokes from the frame reader to the upstream writer.
type inputQueue struct {
	mu     sync.Mutex
	ready  *sync.Cond
	room   *sync.Cond
	frames [][]byte
	bytes  int
	limit  int
	closed bool
	onFull func()
}

func newInputQueue(limit int, onFull func()) *inputQueue {
	q := &inputQueue{limit: limit, onFull: onFull}
	q.ready = sync.NewCond(&q.mu)
	q.room = sync.NewCond(&q.mu)
	return q
}

// push blocks while the queue is full, calling onFull once before it waits.
func (q *inputQueue) push(p []byte) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.full(len(p)) && !q.closed {
		q.onFull()
		for q.full(len(p)) && !q.closed {
			q.room.Wait()
		}
	}
	if q.closed {
		return errInputClosed
	}
	q.frames = append(q.frames, append([]byte(nil), p...))
	q.bytes += len(p)
	q.ready.Signal()
	return nil
}

// full lets a single oversized frame through an empty queue.
func (q *inputQueue) full(n int) bool {
	return q.bytes > 0 && q.bytes+n > q.limit
}

func (q *inputQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.ready.Broadcast()
	q.room.Broadcast()
}

// drainTo writes queued keystrokes in order until the queue is closed and
// empty, or a write fails.
func (q *inputQueue) drainTo(w io.Writer) error {
	for {
		q.mu.Lock()
		for len(q.frames) == 0 && !q.closed {
			q.ready.Wait()
		}
		if len(q.frames) == 0 {
			q.mu.Unlock()
			return nil
		}
		frame := q.frames[0]
		q.frames[0] = nil
		q.frames = q.frames[1:]
		q.bytes -= len(frame)
		q.room.Signal()
		q.mu.Unlock()
		if _, err := w.Write(frame); err != nil {
			return err
		}
	}
}

// latestSize keeps only the newest requested size for a resize worker.
type latestSize struct {
	pending chan [2]int
	done    chan struct{}
	stopped chan struct{}
}

func newLatestSize() *latestSize {
	return &latestSize{
		pending: make(chan [2]int, 1),
		done:    make(chan struct{}),
		stopped: make(chan struct{}),
	}
}

func (l *latestSize) set(cols, rows int) {
	for {
		select {
		case l.pending <- [2]int{cols, rows}:
			return
		default:
		}
		select {
		case <-l.pending:
		default:
		}
	}
}

// run applies sizes until close, then applies the last one still pending. A
// panic in one apply is logged and the next size is still applied.
func (l *latestSize) run(resize func(cols, rows int)) {
	defer close(l.stopped)
	apply := func(cols, rows int) { Guard("terminal resize", func() { resize(cols, rows) })() }
	for {
		select {
		case size := <-l.pending:
			apply(size[0], size[1])
		case <-l.done:
			select {
			case size := <-l.pending:
				apply(size[0], size[1])
			default:
			}
			return
		}
	}
}

func (l *latestSize) close() { close(l.done) }

type flowGate struct {
	mu      sync.Mutex
	resumed chan struct{}
	closed  bool
}

func (g *flowGate) pause() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.resumed == nil && !g.closed {
		g.resumed = make(chan struct{})
	}
}

func (g *flowGate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.resumed != nil {
		close(g.resumed)
		g.resumed = nil
	}
}

// close releases the gate for good: once input has ended no resume can follow.
func (g *flowGate) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	g.release()
}

func (g *flowGate) wait(ctx context.Context) error {
	g.mu.Lock()
	resumed := g.resumed
	g.mu.Unlock()
	if resumed == nil {
		return nil
	}
	select {
	case <-resumed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func channelResizer(ch Channel) func(cols, rows int) {
	r, ok := ch.(Resizer)
	if !ok {
		return nil
	}
	return func(cols, rows int) { _ = r.Resize(cols, rows) }
}

// TerminalDrainGrace bounds how long ServeTerminal keeps relaying upstream
// output after the client's input ends, so a reply already on its way (the
// output of a last command) still reaches the client.
const TerminalDrainGrace = 2 * time.Second

// ServeTerminal bridges an interactive channel to the terminal panel in both
// directions until either side ends, applying the panel's resize and flow
// control. It is the one way to serve a terminal from a Channel; use
// NewTerminalBridge for an upstream that is not a Channel. When input ends
// first, the upstream's write side is closed if it supports CloseWrite and its
// output is drained for up to TerminalDrainGrace. A clean upstream EOF or a
// client disconnect returns nil.
func ServeTerminal(client ClientStream, ch Channel) error {
	bridge := NewTerminalBridge(client, channelResizer(ch))
	output := GoErr("terminal output", func() error {
		_, err := io.Copy(bridge.Output(), ch)
		return err
	})
	input := GoErr("terminal input copy", func() error { return bridge.CopyInput(ch) })
	ctx := client.Context()
	select {
	case <-ctx.Done():
		return nil
	case err := <-output:
		return terminalResult(ctx, err)
	case err := <-input:
		if err != nil && !errors.Is(err, io.EOF) {
			return terminalResult(ctx, err)
		}
		if cw, ok := ch.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		grace := time.NewTimer(TerminalDrainGrace)
		defer grace.Stop()
		select {
		case err := <-output:
			return terminalResult(ctx, err)
		case <-ctx.Done():
		case <-grace.C:
		}
		return nil
	}
}

func terminalResult(ctx context.Context, err error) error {
	if err == nil || errors.Is(err, io.EOF) || ctx.Err() != nil {
		return nil
	}
	return err
}
