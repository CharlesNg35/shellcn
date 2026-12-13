package server

import (
	"bytes"
	"encoding/json"
	"net"
	"net/url"
	"sync"
	"time"

	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Bounds of the per-session metrics history: a session viewing many targets
// keeps the most recently viewed streams, each capped by age, count and size.
const (
	maxHistoryStreams = 32
	maxHistoryFrames  = 3600
	maxHistoryBytes   = 1 << 20
)

type metricsHistoryKey struct{}

// metricsHistories holds, for one session, the recent frames of every metrics
// stream viewed in it, so a viewer that (re)subscribes gets them back as one
// backfill frame instead of an empty chart.
type metricsHistories struct {
	mu    sync.Mutex
	rings map[string]*metricsRing
	clock uint64
}

type metricsRing struct {
	frames []historyFrame
	bytes  int
	used   uint64
}

type historyFrame struct {
	ts   int64
	data []byte
}

func newMetricsHistories() *metricsHistories {
	return &metricsHistories{rings: map[string]*metricsRing{}}
}

func historyKey(routeID string, params map[string]string) string {
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	return routeID + "?" + q.Encode()
}

func (h *metricsHistories) ringLocked(key string) *metricsRing {
	h.clock++
	r, ok := h.rings[key]
	if !ok {
		if len(h.rings) >= maxHistoryStreams {
			h.evictLocked()
		}
		r = &metricsRing{}
		h.rings[key] = r
	}
	r.used = h.clock
	return r
}

func (h *metricsHistories) evictLocked() {
	var oldest string
	var at uint64
	for k, r := range h.rings {
		if oldest == "" || r.used < at {
			oldest, at = k, r.used
		}
	}
	delete(h.rings, oldest)
}

// backfill returns the stream's frames from the last window as one
// {"backfill": [...]} frame, or nil when there are none.
func (h *metricsHistories) backfill(key string, window time.Duration, now time.Time) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.ringLocked(key)
	from := now.Add(-window).UnixMilli()
	var buf bytes.Buffer
	for _, f := range r.frames {
		if f.ts < from {
			continue
		}
		if buf.Len() == 0 {
			buf.WriteString(`{"` + plugin.MetricsBackfillKey + `":[`)
		} else {
			buf.WriteByte(',')
		}
		buf.Write(f.data)
	}
	if buf.Len() == 0 {
		return nil
	}
	buf.WriteString("]}\n")
	return buf.Bytes()
}

// record keeps one live frame. Backfill frames, frames without a time and
// frames older than the newest one kept are skipped.
func (h *metricsHistories) record(key string, frame []byte, window time.Duration) {
	var probe struct {
		TS       json.Number     `json:"ts"`
		Backfill json.RawMessage `json:"backfill"`
	}
	if json.Unmarshal(frame, &probe) != nil || probe.Backfill != nil {
		return
	}
	ts, err := probe.TS.Int64()
	if err != nil {
		f, ferr := probe.TS.Float64()
		if ferr != nil {
			return
		}
		ts = int64(f)
	}
	data := bytes.TrimSpace(frame)
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.ringLocked(key)
	if n := len(r.frames); n > 0 && ts <= r.frames[n-1].ts {
		return
	}
	r.frames = append(r.frames, historyFrame{ts: ts, data: bytes.Clone(data)})
	r.bytes += len(data)
	from := ts - window.Milliseconds()
	drop := 0
	for drop < len(r.frames) && (r.frames[drop].ts < from || len(r.frames)-drop > maxHistoryFrames || r.bytes > maxHistoryBytes) {
		r.bytes -= len(r.frames[drop].data)
		drop++
	}
	if drop > 0 {
		r.frames = append(r.frames[:0], r.frames[drop:]...)
	}
}

// recordingConn passes every write through and keeps a copy of each frame in
// the session's history.
type recordingConn struct {
	net.Conn
	history *metricsHistories
	key     string
	window  time.Duration
}

// Write records the frame before sending it, so a viewer that subscribes after
// receiving it always finds it in the backfill.
func (c *recordingConn) Write(p []byte) (int, error) {
	c.history.record(c.key, p, c.window)
	return c.Conn.Write(p)
}

func metricsHistoryWindow(stream plugin.Stream) time.Duration {
	switch {
	case stream.Kind != plugin.StreamMetrics, stream.History < 0:
		return 0
	case stream.History == 0:
		return plugin.DefaultMetricsHistory
	default:
		return stream.History
	}
}

// withMetricsHistory replays the session's recent frames of a metrics stream
// to the new viewer and records the live ones; other streams pass through.
func (s *Server) withMetricsHistory(res resolved, handle *session.Handle, out net.Conn) net.Conn {
	stream, _ := s.stream(res)
	window := metricsHistoryWindow(stream)
	if window <= 0 {
		return out
	}
	history := handle.Attachment(metricsHistoryKey{}, func() any { return newMetricsHistories() }).(*metricsHistories)
	key := historyKey(res.route.ID, res.params)
	if frame := history.backfill(key, window, time.Now()); frame != nil {
		_, _ = out.Write(frame)
	}
	return &recordingConn{Conn: out, history: history, key: key, window: window}
}
