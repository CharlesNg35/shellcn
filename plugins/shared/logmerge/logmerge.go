// Package logmerge merges the log streams of several sources (the containers
// of a pod or of a Compose project) into one viewer stream whose lines carry a
// "[source] " prefix, the form the log viewer colours and filters by.
package logmerge

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// MaxLineBytes bounds one merged line; the rest of a longer line is dropped
// with a marker so one source cannot hold the shared stream.
const MaxLineBytes = 1 << 20

// Prefix is the source tag the log viewer reads off the start of a line.
func Prefix(source string) string { return "[" + source + "] " }

// Lines calls fn with each line of src, without its newline and cut to
// MaxLineBytes with a "… [truncated N bytes]" marker. A last line without a
// newline is delivered too. It stops when src ends (nil for EOF), ctx is done,
// or fn returns an error. fn must copy a line it keeps: the buffer is reused.
func Lines(ctx context.Context, src io.Reader, fn func(line []byte) error) error {
	r := bufio.NewReaderSize(src, 64*1024)
	var line []byte
	dropped := 0
	for {
		chunk, err := r.ReadSlice('\n')
		complete := len(chunk) > 0 && chunk[len(chunk)-1] == '\n'
		if complete {
			chunk = chunk[:len(chunk)-1]
		}
		room := max(MaxLineBytes-len(line), 0)
		if len(chunk) > room {
			dropped += len(chunk) - room
			chunk = chunk[:room]
		}
		line = append(line, chunk...)
		ended := err != nil && !errors.Is(err, bufio.ErrBufferFull)
		if complete || (ended && len(line) > 0) {
			if dropped > 0 {
				line = fmt.Appendf(line, " … [truncated %d bytes]", dropped)
			}
			if ferr := fn(line); ferr != nil {
				return ferr
			}
			line, dropped = line[:0], 0
		}
		if ctx.Err() != nil {
			return nil
		}
		switch {
		case err == nil, errors.Is(err, bufio.ErrBufferFull):
		case errors.Is(err, io.EOF), errors.Is(err, context.Canceled):
			return nil
		default:
			return err
		}
	}
}

// Copy writes every line of src to w with prefix in front.
func Copy(ctx context.Context, w *Writer, src io.Reader, prefix string) error {
	return Lines(ctx, src, func(line []byte) error { return w.Line(prefix, line) })
}

// Writer serializes whole lines and notices from concurrent sources onto one
// client stream.
type Writer struct {
	mu  sync.Mutex
	out io.Writer
}

// NewWriter wraps the client stream the merged lines go to.
func NewWriter(out io.Writer) *Writer { return &Writer{out: out} }

// Line writes prefix, line and a newline as one write.
func (w *Writer) Line(prefix string, line []byte) error {
	buf := make([]byte, 0, len(prefix)+len(line)+1)
	buf = append(append(append(buf, prefix...), line...), '\n')
	w.mu.Lock()
	defer w.mu.Unlock()
	_, err := w.out.Write(buf)
	return err
}

// Notice writes a viewer notice (shown apart from the log lines).
func (w *Writer) Notice(format string, args ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = plugin.WriteLogNotice(w.out, format, args...)
}
