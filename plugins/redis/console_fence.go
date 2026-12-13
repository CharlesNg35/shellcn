package redis

import (
	"io"
	"sync"
	"time"
)

// answerSettle is how long after a confirmation prompt is shown input still
// counts as typed ahead: keys already on their way when the prompt was
// written, which no one could have typed in answer to it. Short enough that
// no one reading the prompt answers within it.
var answerSettle = 100 * time.Millisecond

// maxPastedLine caps a pasted line as x/term caps a typed one (4096), which
// it does not do inside a bracketed paste: a huge paste would otherwise be
// echoed back in full.
const maxPastedLine = 4096

// inputFence sits between the terminal bridge and the line editor. fence drops
// every byte the bridge had received when it was called, whatever arrives in
// the settle time after it, and the rest of any bracketed paste open in
// either, so the answer to a confirmation prompt is what the user typed after
// seeing it: never type-ahead, never a paste.
type inputFence struct {
	w io.Writer

	mu       sync.Mutex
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
	// pastedLine counts the bytes of the current pasted line; clipping drops
	// the rest of a line past maxPastedLine.
	pastedLine int
	clipping   bool
}

func (f *inputFence) fence(received int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.until = max(f.until, received)
	f.settle = time.Now().Add(answerSettle)
	f.pasted = false
	if f.inPaste {
		f.draining = true
	}
	// The editor that read the start of a marker is replaced, so its tail
	// would read as typed text.
	if f.marker.n > 0 {
		f.markerEarly = true
	}
}

// clip reports whether a pasted byte falls past the line cap; the cap cuts at
// a rune boundary and lifts at the next line.
func (f *inputFence) clip(b byte) bool {
	switch {
	case b == '\r' || b == '\n':
		f.pastedLine, f.clipping = 0, false
	case f.clipping:
	case f.pastedLine >= maxPastedLine && b&0xC0 != 0x80:
		f.clipping = true
	default:
		f.pastedLine++
	}
	return f.clipping
}

// pastedSinceFence reports a paste delivered after the last fence, even one
// whose line was then ended by a typed Enter.
func (f *inputFence) pastedSinceFence() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pasted
}

func (f *inputFence) Write(p []byte) (int, error) {
	f.mu.Lock()
	settling := time.Now().Before(f.settle)
	var keep []byte
	for i, b := range p {
		early := settling || f.offset < f.until
		f.offset++
		if b == 0x1b {
			f.markerEarly = early
		}
		mark := f.marker.feed(b)
		// A marker begun in the dropped region is dropped whole, so no tail
		// of it reaches the editor as typed text.
		drop := early || f.draining || f.markerEarly && (f.marker.n > 0 || mark != 0)
		switch mark {
		case pasteStartMark:
			f.inPaste = true
			f.pastedLine, f.clipping = 0, false
			if f.markerEarly {
				f.draining, drop = true, true
			} else {
				f.pasted = true
			}
		case pasteEndMark:
			f.inPaste = false
			if f.draining {
				f.draining, drop = false, true
			}
		}
		if early && f.inPaste {
			f.draining = true
		}
		if !drop && f.inPaste && f.marker.n == 0 && mark == 0 {
			drop = f.clip(b)
		}
		switch {
		case drop && keep == nil:
			keep = append(make([]byte, 0, len(p)), p[:i]...)
		case !drop && keep != nil:
			keep = append(keep, b)
		}
	}
	f.mu.Unlock()
	if keep == nil {
		keep = p
	}
	if len(keep) == 0 {
		return len(p), nil
	}
	if _, err := f.w.Write(keep); err != nil {
		return 0, err
	}
	return len(p), nil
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
