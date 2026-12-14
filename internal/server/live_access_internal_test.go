package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/session"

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
	ls := &liveStream{close: func(streamEnd) { closes.Add(1) }}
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

// stuckUsers never answers and ignores its context, like a stuck database.
type stuckUsers struct {
	store.UserStore
	started atomic.Int32
	release chan struct{}
}

func (s *stuckUsers) GetByID(context.Context, string) (models.User, error) {
	s.started.Add(1)
	<-s.release
	return models.User{}, errors.New("released")
}

func TestAStuckStoreHoldsAFewReadsPerCheckNotOnePerUser(t *testing.T) {
	users := &stuckUsers{release: make(chan struct{})}
	t.Cleanup(func() { close(users.release) })
	s := New(Deps{
		Audit:              &countingAudit{},
		Store:              &store.Store{Users: users},
		LiveRecheckTimeout: 60 * time.Millisecond,
	})
	var streams []*liveStream
	var closes atomic.Int32
	for i := range 12 {
		ls := &liveStream{close: func(streamEnd) { closes.Add(1) }}
		ls.res.user.ID = fmt.Sprintf("user-%d", i)
		ls.res.route = plugin.Route{ID: "x.stream"}
		streams = append(streams, ls)
	}
	s.recheckStreams(context.Background(), streams, triggeredCheck)
	// Reads started after the deadline would still be getting scheduled.
	time.Sleep(100 * time.Millisecond)
	if n := users.started.Load(); n > 4 {
		t.Fatalf("stuck reads started = %d for 12 users, want about 3 (the check's deadline over the per-read timeout)", n)
	}
	if n := closes.Load(); n != 12 {
		t.Fatalf("streams ended = %d, want all 12: a triggered check fails closed", n)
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
	if err := sessions.Destroy(sess.ID); err != nil {
		t.Fatal(err)
	}
	var closes atomic.Int32
	ls := &liveStream{authSession: sess.ID, close: func(streamEnd) { closes.Add(1) }}
	ls.res.user.ID = "u"
	ls.res.route = plugin.Route{ID: "x.stream"}
	s.recheckStreams(context.Background(), []*liveStream{ls}, periodicCheck)
	if closes.Load() != 1 {
		t.Fatal("a stream of a signed-out browser session stayed open")
	}
}

// A session that idles out and is acquired again while a sweep lists the open
// sessions is missing from that listing, but must stay under the sweep.
func TestASessionReacquiredDuringASweepStaysSwept(t *testing.T) {
	var l liveStreams
	key := session.Key{ConnectionID: "c", ActorScope: "u"}
	l.addSession(key)
	kept := l.sweptSessions(func() []session.Key {
		l.touchSession(key)
		return nil
	})
	if len(kept) != 0 {
		t.Fatalf("swept %v, want nothing this round", kept)
	}
	if !l.touchSession(key) {
		t.Fatal("a session acquired again during the sweep was dropped from it")
	}
	l.sweptSessions(func() []session.Key { return nil })
	if l.touchSession(key) {
		t.Fatal("a session gone for a whole sweep was kept")
	}
}
