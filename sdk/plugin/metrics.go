package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"
)

// MetricsSampler takes one metrics sample. An error marks the sample as
// unavailable; the stream keeps going and retries.
type MetricsSampler func(ctx context.Context, at time.Time) (map[string]any, error)

// PartialSample marks a sample that read only some of its sources (one of
// several nodes or endpoints failed): return the values it has with
// PartialSample(cause). ServeMetrics sends them with "metricsPartial": true
// and the cause as "message", and keeps the interval; the panel charts what
// came and says what is missing.
func PartialSample(cause error) error {
	if cause == nil {
		return nil
	}
	return &partialSample{cause: cause}
}

type partialSample struct{ cause error }

func (p *partialSample) Error() string { return "partial sample: " + p.cause.Error() }
func (p *partialSample) Unwrap() error { return p.cause }

// MaxMetricsBackoff caps the retry delay after consecutive failed samples.
const MaxMetricsBackoff = 30 * time.Second

// ServeMetrics streams one JSON frame per interval until the client leaves.
// Every frame carries "ts" (unix milliseconds of when sampling started) unless
// the sampler set its own; samplers deriving rates should use the same `at`.
// A failed sample sends {"metricsAvailable": false, "message": ...} and backs
// off (doubling up to MaxMetricsBackoff) instead of ending the stream; the
// first good sample restores the interval. A sample returning values with a
// PartialSample error is sent with "metricsPartial": true and its message.
func ServeMetrics(rc *RequestContext, client ClientStream, interval time.Duration, sample MetricsSampler) error {
	enc := json.NewEncoder(client)
	wait := interval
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
		at := time.Now()
		frame, err := sample(rc.Ctx, at)
		if rc.Ctx.Err() != nil || client.Context().Err() != nil {
			return nil
		}
		var partial *partialSample
		switch {
		case err != nil && len(frame) > 0 && errors.As(err, &partial):
			frame["metricsPartial"] = true
			frame["message"] = UserMessage(partial.cause)
			wait = interval
		case err != nil:
			frame = map[string]any{"metricsAvailable": false, "message": UserMessage(err)}
			wait = min(max(wait*2, interval), max(MaxMetricsBackoff, interval))
		default:
			wait = interval
			if frame == nil {
				frame = map[string]any{}
			}
		}
		if _, ok := frame["ts"]; !ok {
			frame["ts"] = at.UnixMilli()
		}
		if err := enc.Encode(frame); err != nil {
			if client.Context().Err() != nil || rc.Ctx.Err() != nil {
				return nil
			}
			return err
		}
		timer.Reset(wait)
	}
}

// CounterRates turns monotonically increasing counters into per-second rates
// between consecutive samples. A counter that goes backwards (restart, wrap)
// yields no rate for that sample.
type CounterRates struct {
	prev map[string]float64
	at   time.Time
}

// RatePair names a cumulative counter key and the rate key derived from it.
type RatePair struct {
	Counter string
	Rate    string
}

// Apply adds the rate keys to frame, using at as the sample time.
func (r *CounterRates) Apply(frame map[string]any, at time.Time, pairs ...RatePair) {
	dt := at.Sub(r.at).Seconds()
	next := make(map[string]float64, len(pairs))
	for _, p := range pairs {
		cur, ok := metricNumber(frame[p.Counter])
		if !ok {
			continue
		}
		next[p.Counter] = cur
		if old, seen := r.prev[p.Counter]; seen && dt > 0 && cur >= old {
			frame[p.Rate] = (cur - old) / dt
		}
	}
	r.prev, r.at = next, at
}

func metricNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// MetricsBackfillKey names the frame that carries past samples:
// {"backfill": [frame, ...]}, oldest first, each frame with its own "ts".
const MetricsBackfillKey = "backfill"

// DefaultMetricsHistory is how much recent history the core keeps per session
// for a metrics stream that does not declare its own Stream.History.
const DefaultMetricsHistory = time.Hour

// NoMetricsHistory turns a stream's history off when set as Stream.History.
const NoMetricsHistory time.Duration = -1

// WriteMetricsBackfill sends past samples in one frame before the live ones,
// for plugins whose target keeps its own history (an RRD, an agent buffer).
// Charts merge it with any history the core replays. No frames, no write.
func WriteMetricsBackfill(client io.Writer, frames []map[string]any) error {
	if len(frames) == 0 {
		return nil
	}
	return json.NewEncoder(client).Encode(map[string]any{MetricsBackfillKey: frames})
}
