package redis

import (
	"io"
	"sync"
	"time"
)

// answerSettle is how long after a confirmation prompt is shown input still
// counts as typed ahead: keys already on their way when the prompt was
// written. Everything the server had received by then is dropped exactly;
// this window only covers keys in flight, so it is a little above a typical
// round trip and well below the time anyone takes to read the question.
var answerSettle = 150 * time.Millisecond

// maxPastedLine is the longest pasted line the console runs, as x/term caps
// a typed one; it does not cap inside a bracketed paste. A longer pasted line
// is refused whole rather than cut, since a cut command does something else.
const maxPastedLine = 4096

// oversizeMark replaces the rest of a pasted line past maxPastedLine. NUL is
// dropped from input, so only the console's own input puts it in a line.
const oversizeMark = '\x00'

// inputBacklog bounds the keystrokes held for the line editor; past it the
// bridge waits, so a huge paste is paced rather than buffered.
const inputBacklog = 64 << 10

// consoleInput carries keystrokes from the terminal bridge to the line
// editor. fence drops, synchronously, every byte the bridge had received when
// it was called, whether the editor has read it yet or not; then whatever
// arrives in the settle time after it, and the rest of any bracketed paste
// open in either. So the answer to a confirmation prompt is what the user
// typed after seeing it: never type-ahead, never a paste.
type consoleInput struct {
	mu     sync.Mutex
	ready  *sync.Cond
	room   *sync.Cond
	buf    []byte
	closed error

	offset   int64
	until    int64
	settle   time.Time
	draining bool
	inPaste  bool
	marker   pasteMarker
	// markerEarly marks a paste marker begun in the dropped region.
	markerEarly bool
	// pasted records a paste delivered since the last fence.
	pasted bool
	// pastedLine counts the bytes of the current pasted line; oversize drops
	// the rest of a line past maxPastedLine, after one oversizeMark.
	pastedLine int
	oversize   bool
}

func newConsoleInput() *consoleInput {
	in := &consoleInput{}
	in.ready = sync.NewCond(&in.mu)
	in.room = sync.NewCond(&in.mu)
	return in
}

// fence drops everything received so far; received is the bridge's count.
func (in *consoleInput) fence(received int64) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.until = max(in.until, received)
	in.buf = nil
	in.settle = time.Now().Add(answerSettle)
	in.pasted = false
	if in.inPaste {
		in.draining = true
	}
	// The editor that read the start of a marker is replaced, so its tail
	// would read as typed text.
	if in.marker.n > 0 {
		in.markerEarly = true
	}
	in.room.Broadcast()
}

// pastedSinceFence reports a paste delivered after the last fence, even one
// whose line was then ended by a typed Enter.
func (in *consoleInput) pastedSinceFence() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.pasted
}

func (in *consoleInput) Read(p []byte) (int, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	for len(in.buf) == 0 && in.closed == nil {
		in.ready.Wait()
	}
	if len(in.buf) == 0 {
		return 0, in.closed
	}
	n := copy(p, in.buf)
	in.buf = in.buf[n:]
	in.room.Broadcast()
	return n, nil
}

// CloseWithError ends input; Read returns err (io.EOF when nil) once the
// buffer is drained.
func (in *consoleInput) CloseWithError(err error) {
	if err == nil {
		err = io.EOF
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed == nil {
		in.closed = err
	}
	in.ready.Broadcast()
	in.room.Broadcast()
}

func (in *consoleInput) Write(p []byte) (int, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed != nil {
		return 0, io.ErrClosedPipe
	}
	settling := time.Now().Before(in.settle)
	for _, b := range p {
		if keep, ok := in.filter(b, settling); ok {
			in.buf = append(in.buf, keep)
		}
	}
	in.ready.Broadcast()
	for len(in.buf) > inputBacklog && in.closed == nil {
		in.room.Wait()
	}
	return len(p), nil
}

// filter decides what one input byte becomes: itself, nothing, or the
// oversize mark that makes the console refuse the line.
func (in *consoleInput) filter(b byte, settling bool) (byte, bool) {
	early := settling || in.offset < in.until
	in.offset++
	if b == 0x1b {
		in.markerEarly = early
	}
	mark := in.marker.feed(b)
	// A marker begun in the dropped region is dropped whole, so no tail of
	// it reaches the editor as typed text.
	drop := early || in.draining || in.markerEarly && (in.marker.n > 0 || mark != 0)
	switch mark {
	case pasteStartMark:
		in.inPaste = true
		in.pastedLine, in.oversize = 0, false
		if in.markerEarly {
			in.draining, drop = true, true
		} else {
			in.pasted = true
		}
	case pasteEndMark:
		in.inPaste = false
		if in.draining {
			in.draining, drop = false, true
		}
	}
	if early && in.inPaste {
		in.draining = true
	}
	if drop || b == 0 {
		return 0, false
	}
	if in.inPaste && in.marker.n == 0 && mark == 0 {
		return in.capLine(b)
	}
	return b, true
}

// capLine passes a pasted byte until its line is too long; then it puts one
// oversizeMark in the line and drops the rest of it.
func (in *consoleInput) capLine(b byte) (byte, bool) {
	switch {
	case b == '\r' || b == '\n':
		in.pastedLine, in.oversize = 0, false
		return b, true
	case in.oversize:
		return 0, false
	case in.pastedLine >= maxPastedLine && b&0xC0 != 0x80:
		in.oversize = true
		return oversizeMark, true
	}
	in.pastedLine++
	return b, true
}

const (
	pasteStartMark = 1 + iota
	pasteEndMark
)

// pasteMarker matches the bracketed paste markers ESC[200~ and ESC[201~
// across writes.
type pasteMarker struct {
	n     int
	digit byte
}

const pastePrefix = "\x1b[20"

func (m *pasteMarker) feed(b byte) int {
	switch {
	case m.n < len(pastePrefix):
		if b == pastePrefix[m.n] {
			m.n++
			return 0
		}
	case m.n == len(pastePrefix):
		if b == '0' || b == '1' {
			m.digit = b
			m.n++
			return 0
		}
	default:
		if b == '~' {
			m.n = 0
			if m.digit == '0' {
				return pasteStartMark
			}
			return pasteEndMark
		}
	}
	m.n = 0
	if b == 0x1b {
		m.n = 1
	}
	return 0
}
