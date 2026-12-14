package plugin

import (
	"context"
	"time"
)

// SessionResolver returns the request's typed session, as SessionAs does.
type SessionResolver[S any] func(rc *RequestContext) (S, error)

// SessionRead is a route handler returning read(session, ctx).
func SessionRead[S, T any](resolve SessionResolver[S], read func(S, context.Context) (T, error)) Handler {
	return func(rc *RequestContext) (any, error) {
		s, err := resolve(rc)
		if err != nil {
			return nil, err
		}
		return read(s, rc.Ctx)
	}
}

// SessionMetrics is a metrics stream handler serving frame(session, ctx)
// every interval through ServeMetrics.
func SessionMetrics[S any](resolve SessionResolver[S], interval time.Duration, frame func(S, context.Context) (map[string]any, error)) StreamHandler {
	return func(rc *RequestContext, client ClientStream) error {
		s, err := resolve(rc)
		if err != nil {
			return err
		}
		return ServeMetrics(rc, client, interval, func(ctx context.Context, _ time.Time) (map[string]any, error) {
			return frame(s, ctx)
		})
	}
}
