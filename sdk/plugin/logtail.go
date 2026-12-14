package plugin

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MaxLogTail caps the tail a logs stream may ask for.
const MaxLogTail = 10000

// LogWindow is the part of a source's log a logs stream asks for: the lines
// at or after Since (zero: from the start), and of those the last Tail (0:
// all of them). Ago is set when since was a duration, for a source that takes
// a relative window on its own clock. Cursor is the last resume cursor the
// source sent (WriteLogCursor), which the viewer sends back on a reconnect.
type LogWindow struct {
	Since  time.Time
	Ago    time.Duration
	Tail   int
	Cursor string
}

// ParseLogWindow reads the since and tail params of a logs stream
// (LogStreamConfig.Since/Tail). since is a duration back from now ("15m"), an
// RFC 3339 time, or blank/"all" for the start; after a reconnect the viewer
// sends the time of the last line it shows, so a source must include lines
// at exactly Since. tail is a line count up to MaxLogTail, "all", or blank
// for defTail. cursor is the source's own resume cursor, passed through.
func ParseLogWindow(rc *RequestContext, now time.Time, defTail int) (LogWindow, error) {
	var w LogWindow
	switch since := strings.TrimSpace(rc.ParamOrQuery("since")); since {
	case "", "all":
	default:
		if d, err := time.ParseDuration(since); err == nil && d > 0 {
			w.Since, w.Ago = now.Add(-d), d
		} else if t, err := time.Parse(time.RFC3339Nano, since); err == nil {
			w.Since = t
		} else {
			return LogWindow{}, fmt.Errorf("%w: since must be a duration such as 15m or an RFC 3339 time", ErrInvalidInput)
		}
	}
	w.Cursor = strings.TrimSpace(rc.ParamOrQuery("cursor"))
	if err := checkLogCursor(w.Cursor); err != nil {
		return LogWindow{}, err
	}
	switch tail := strings.TrimSpace(rc.ParamOrQuery("tail")); tail {
	case "":
		w.Tail = defTail
	case "all":
	default:
		n, err := strconv.Atoi(tail)
		if err != nil || n < 0 || n > MaxLogTail {
			return LogWindow{}, fmt.Errorf("%w: tail must be a line count up to %d, or all", ErrInvalidInput, MaxLogTail)
		}
		w.Tail = n
	}
	return w, nil
}

// Includes reports whether a line written at `at` falls in the window; an
// untimed line always does.
func (w LogWindow) Includes(at time.Time) bool {
	return at.IsZero() || w.Since.IsZero() || !at.Before(w.Since)
}

// LogFetcher returns a source's lines at or after since (zero: from the
// start), oldest first. Every line needs its At, which is the cursor.
type LogFetcher func(ctx context.Context, since time.Time) ([]LogLine, error)

// FollowLogs serves a logs stream from a source that is read by polling (a
// log search API with no follow mode). It writes the window's lines, then
// every interval fetches from the newest time sent and writes what is new
// until the client leaves. Lines at the cursor time already sent are not
// repeated, so the source may include lines at exactly since. A fetch error
// ends the stream with that error.
func FollowLogs(rc *RequestContext, client ClientStream, window LogWindow, interval time.Duration, fetch LogFetcher) error {
	cursor := logCursor{since: window.Since}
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
		lines, err := fetch(rc.Ctx, cursor.since)
		if rc.Ctx.Err() != nil || client.Context().Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		lines = cursor.fresh(lines, window)
		if first && window.Tail > 0 && len(lines) > window.Tail {
			lines = lines[len(lines)-window.Tail:]
		}
		first = false
		for _, line := range lines {
			if err := WriteLogLine(client, line); err != nil {
				return quietOnLeave(rc, client, err)
			}
		}
		timer.Reset(interval)
	}
}

// logCursor is the newest time sent and the lines sent at exactly that time.
type logCursor struct {
	since time.Time
	atTip map[tipLine]bool
}

type tipLine struct{ source, text string }

func (c *logCursor) fresh(lines []LogLine, window LogWindow) []LogLine {
	out := lines[:0:0]
	for _, line := range lines {
		key := tipLine{line.Source, line.Text}
		if !window.Includes(line.At) || line.At.Before(c.since) || (line.At.Equal(c.since) && c.atTip[key]) {
			continue
		}
		if !line.At.Equal(c.since) || c.atTip == nil {
			c.since, c.atTip = line.At, map[tipLine]bool{}
		}
		c.atTip[key] = true
		out = append(out, line)
	}
	return out
}
