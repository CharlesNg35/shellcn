package plugin

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// LogCursorMark starts a line of a logs stream that carries the source's
// resume cursor (a change-feed sequence, a revision) rather than a log line.
// The viewer keeps the newest and sends it back as the stream's `cursor`
// param when it reconnects; it never shows the line.
const LogCursorMark = "\x1d"

const cursorMark byte = 0x1d

// MaxLogCursor caps the length of a resume cursor.
const MaxLogCursor = 1024

func checkLogCursor(cursor string) error {
	if len(cursor) > MaxLogCursor || strings.ContainsAny(cursor, "\r\n") {
		return fmt.Errorf("%w: cursor must be one line of at most %d bytes", ErrInvalidInput, MaxLogCursor)
	}
	return nil
}

// WriteLogCursor tells the viewer where the stream can resume: after a
// reconnect it sends cursor back, and ParseLogWindow returns it as
// LogWindow.Cursor. The cursor is opaque to the viewer and the core.
func WriteLogCursor(w io.Writer, cursor string) error {
	if cursor == "" {
		return nil
	}
	if err := checkLogCursor(cursor); err != nil {
		return err
	}
	line := LogCursorMark + cursor + "\n"
	if g, ok := w.(*logStream); ok {
		return g.writeControl(line)
	}
	_, err := io.WriteString(w, line)
	return err
}

// LogPager returns a source's lines after cursor (blank: from the window's
// start), oldest first, and the cursor to read on from.
type LogPager func(ctx context.Context, cursor string) (lines []LogLine, next string, err error)

// FollowLogsFrom serves a logs stream from a source read by polling a change
// feed with its own cursor (CouchDB _changes, etcd revisions). It starts at
// window.Cursor, writes each page's lines and then the new cursor, and polls
// every interval until the client leaves. Without a cursor the first page is
// cut to the window's Since and Tail. A fetch error ends the stream.
func FollowLogsFrom(rc *RequestContext, client ClientStream, window LogWindow, interval time.Duration, page LogPager) error {
	cursor := window.Cursor
	first := true
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-client.Context().Done():
			return nil
		case <-rc.Ctx.Done():
			return nil
		case <-timer.C:
		}
		lines, next, err := page(rc.Ctx, cursor)
		if rc.Ctx.Err() != nil || client.Context().Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if first && window.Cursor == "" {
			lines = windowed(lines, window)
		}
		first = false
		for _, line := range lines {
			if err := WriteLogLine(client, line); err != nil {
				return quietOnLeave(rc, client, err)
			}
		}
		if next != "" && next != cursor {
			if err := WriteLogCursor(client, next); err != nil {
				return quietOnLeave(rc, client, err)
			}
			cursor = next
		}
		timer.Reset(interval)
	}
}

func windowed(lines []LogLine, window LogWindow) []LogLine {
	out := lines[:0:0]
	for _, line := range lines {
		if window.Includes(line.At) {
			out = append(out, line)
		}
	}
	if window.Tail > 0 && len(out) > window.Tail {
		out = out[len(out)-window.Tail:]
	}
	return out
}

func quietOnLeave(rc *RequestContext, client ClientStream, err error) error {
	if client.Context().Err() != nil || rc.Ctx.Err() != nil {
		return nil
	}
	return err
}
