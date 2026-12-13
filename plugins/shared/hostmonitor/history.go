package hostmonitor

import (
	"context"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// MetricRates turns the host's cumulative byte counters into per-second rates.
var MetricRates = []plugin.RatePair{
	{Counter: "netBytesRecv", Rate: "netRecvRate"},
	{Counter: "netBytesSent", Rate: "netSentRate"},
	{Counter: "diskReadBytes", Rate: "diskReadRate"},
	{Counter: "diskWriteBytes", Rate: "diskWriteRate"},
}

// History samples the host in the background and keeps the last window of
// metrics frames, so a chart opened on the host starts with its recent past.
type History struct {
	mu     sync.Mutex
	frames []map[string]any
	window time.Duration
}

func NewHistory(window time.Duration) *History {
	return &History{window: window}
}

// Frames returns the kept frames, oldest first.
func (h *History) Frames() []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]map[string]any(nil), h.frames...)
}

func (h *History) add(frame map[string]any, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.frames = append(h.frames, frame)
	from := at.Add(-h.window).UnixMilli()
	drop := 0
	for drop < len(h.frames) && h.frames[drop]["ts"].(int64) < from {
		drop++
	}
	if drop > 0 {
		h.frames = append(h.frames[:0], h.frames[drop:]...)
	}
}

// Run samples every interval until ctx ends. CPU usage comes from the
// recorder's own time deltas: the shared percent helper measures since its
// last caller, which would make live viewers and the recorder skew each other.
func (h *History) Run(ctx context.Context, l *Local, every time.Duration) {
	var rates plugin.CounterRates
	var busy cpuBusy
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for primed := false; ; primed = true {
		at := time.Now()
		frame := l.sample(ctx, false)
		if times, err := cpu.TimesWithContext(ctx, false); err == nil && len(times) > 0 {
			if pct, ok := busy.next(times[0]); ok {
				frame["cpuPct"] = pct
			}
		}
		rates.Apply(frame, at, MetricRates...)
		frame["ts"] = at.UnixMilli()
		// The first sample only primes the CPU and rate baselines; without
		// them it would chart as a point with no CPU and no throughput.
		if primed {
			h.add(frame, at)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type cpuBusy struct {
	prev *cpu.TimesStat
}

func (c *cpuBusy) next(cur cpu.TimesStat) (float64, bool) {
	prev := c.prev
	c.prev = &cur
	if prev == nil {
		return 0, false
	}
	idle := (cur.Idle + cur.Iowait) - (prev.Idle + prev.Iowait)
	total := cpuTotal(cur) - cpuTotal(*prev)
	if total <= 0 {
		return 0, false
	}
	return min(100, max(0, (total-idle)/total*100)), true
}

// Guest time is already counted in user and nice on Linux.
func cpuTotal(t cpu.TimesStat) float64 {
	return t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
}
