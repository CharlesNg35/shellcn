package server

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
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

type fixedUsers struct {
	store.UserStore
	user models.User
}

func (f fixedUsers) GetByID(context.Context, string) (models.User, error) { return f.user, nil }

// The sign-out finds only streams already registered; one that registers just
// after must still end at its first check.
func TestAStreamOfASignedOutSessionEndsAtItsFirstCheck(t *testing.T) {
	sessions := auth.NewSessionManager(time.Hour)
	sess := sessions.Create("u")
	s := New(Deps{
		Audit:      &countingAudit{},
		Store:      &store.Store{Users: fixedUsers{user: models.User{ID: "u"}}},
		SessionMgr: sessions,
	})
	s.endSignedOutStreams(context.Background(), sess.ID)
	sessions.Destroy(sess.ID)
	var closes atomic.Int32
	ls := &liveStream{authSession: sess.ID, close: func() { closes.Add(1) }}
	ls.res.user.ID = "u"
	ls.res.route = plugin.Route{ID: "x.stream"}
	s.recheckStreams(context.Background(), []*liveStream{ls}, periodicCheck)
	if closes.Load() != 1 {
		t.Fatal("a stream of a signed-out browser session stayed open")
	}
}
