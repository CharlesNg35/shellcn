package server

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type countingAudit struct{ n atomic.Int32 }

func (c *countingAudit) Record(context.Context, audit.Event) { c.n.Add(1) }

// A trigger and the periodic sweep can reach the same verdict at once; the
// stream still ends once, with one audit row.
func TestAStreamEndedTwiceIsClosedAndAuditedOnce(t *testing.T) {
	rec := &countingAudit{}
	s := New(Deps{Audit: rec})
	var closes atomic.Int32
	ls := &liveStream{close: func() { closes.Add(1) }}
	ls.res.route = plugin.Route{ID: "x.stream"}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.finish(context.Background(), ls, errors.New("denied"))
		}()
	}
	wg.Wait()
	if rec.n.Load() != 1 || closes.Load() != 1 {
		t.Fatalf("audit rows %d, closes %d; want one of each", rec.n.Load(), closes.Load())
	}
}
