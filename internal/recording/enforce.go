package recording

import (
	"context"
	"errors"
	"time"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// defaultCaptureGrace is how long a stream whose recording is required but
// captured by the browser may run without a chunked recording receiving data.
// The recorder uploads every two seconds, so this tolerates slow networks and
// throttled background tabs.
const defaultCaptureGrace = 30 * time.Second

var errCaptureMissing = errors.New("required desktop recording is not being uploaded")

// needsClientCapture reports whether the stream may only stay open while the
// browser uploads a recording: the policy requires one and the server cannot
// record it itself.
func (s *recSession) needsClientCapture() bool {
	return s.forced && s.capability.Class == plugin.RecordingDesktop &&
		s.capability.DefaultFormat() == plugin.FormatWebMCanvas
}

// enforceClientCapture closes client when the browser has not been uploading
// the required recording for longer than the grace period, so a modified client
// cannot open a forced-recording desktop without being recorded.
func (e *Engine) enforceClientCapture(s *recSession, client plugin.ClientStream, done <-chan struct{}) {
	grace := e.captureGrace
	opened := e.now()
	tick := time.NewTicker(max(grace/4, 10*time.Millisecond))
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-client.Context().Done():
			return
		case <-tick.C:
		}
		now := e.now()
		if now.Sub(opened) < grace {
			continue
		}
		last, ok := e.lastCaptureFor(s.key)
		if ok && now.Sub(last) <= grace {
			continue
		}
		e.audit.Record(context.WithoutCancel(client.Context()), audit.Event{
			User: s.info.User, Event: EventFailed, ConnectionID: s.info.Connection.ID,
			RouteID: s.info.Route.ID, Risk: string(plugin.RiskPrivileged), Result: models.AuditDenied,
			RemoteAddr: s.info.RemoteAddr, Err: errCaptureMissing,
		})
		_ = client.Close()
		return
	}
}

// lastCaptureFor returns when a live chunked recording for the stream key last
// received data.
func (e *Engine) lastCaptureFor(key string) (time.Time, bool) {
	e.mu.Lock()
	recs := make([]*chunkedRec, 0, len(e.chunked))
	for _, cr := range e.chunked {
		recs = append(recs, cr)
	}
	e.mu.Unlock()
	var last time.Time
	found := false
	for _, cr := range recs {
		cr.mu.Lock()
		if !cr.done && cr.key == key && cr.lastChunk.After(last) {
			last, found = cr.lastChunk, true
		}
		cr.mu.Unlock()
	}
	return last, found
}
