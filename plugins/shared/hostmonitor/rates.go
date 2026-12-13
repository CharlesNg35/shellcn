package hostmonitor

import (
	"context"
	"sync"
	"time"
)

// counterSample is one reading of a set of cumulative counters per device.
type counterSample struct {
	at     time.Time
	values map[string]map[string]uint64
}

// counterRates turns cumulative per-device counters into per-second rates
// from the previous reading. A reading older than maxAge is no base for a
// rate (the user sees "now", not an average since the last visit), so the
// caller takes a short second reading instead.
type counterRates struct {
	mu     sync.Mutex
	prev   *counterSample
	maxAge time.Duration
}

const (
	rateMaxAge     = time.Minute
	rateFirstDelay = 500 * time.Millisecond
)

func newCounterRates() *counterRates { return &counterRates{maxAge: rateMaxAge} }

// fresh reports whether a recent reading exists to compute rates against.
func (c *counterRates) fresh(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.prev != nil && now.Sub(c.prev.at) <= c.maxAge
}

// observe records a reading and returns each device's rates against the
// previous one; a device or counter absent before, or that went backwards
// (a reset), gets no rate.
func (c *counterRates) observe(at time.Time, values map[string]map[string]uint64) map[string]map[string]float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	prev := c.prev
	c.prev = &counterSample{at: at, values: values}
	out := map[string]map[string]float64{}
	if prev == nil {
		return out
	}
	elapsed := at.Sub(prev.at).Seconds()
	if elapsed <= 0 {
		return out
	}
	for device, counters := range values {
		before, ok := prev.values[device]
		if !ok {
			continue
		}
		rates := map[string]float64{}
		for name, v := range counters {
			if old, ok := before[name]; ok && v >= old {
				rates[name] = float64(v-old) / elapsed
			}
		}
		out[device] = rates
	}
	return out
}

type counterReader func(context.Context) (map[string]map[string]uint64, error)

// measure reads the counters and their rates. Without a recent reading to
// compare with, it takes two readings rateFirstDelay apart, so the first view
// already shows current rates.
func (c *counterRates) measure(ctx context.Context, read counterReader) (map[string]map[string]uint64, map[string]map[string]float64, error) {
	if !c.fresh(time.Now()) {
		first, err := read(ctx)
		if err != nil {
			return nil, nil, err
		}
		c.observe(time.Now(), first)
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(rateFirstDelay):
		}
	}
	values, err := read(ctx)
	if err != nil {
		return nil, nil, err
	}
	return values, c.observe(time.Now(), values), nil
}
