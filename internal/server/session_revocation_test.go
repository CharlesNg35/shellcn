package server_test

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/server"
)

// A signed-out cookie must stay dead on a restarted instance, or on another
// one sharing the store: the sign-out is the only thing that ends a stolen
// cookie before it expires.
func TestASignOutHoldsAfterARestart(t *testing.T) {
	before := newHarness(t)
	cookie := before.sessions["op"]
	if r := before.do(t, http.MethodGet, "/api/auth/me", "op", nil); r.Status != http.StatusOK {
		t.Fatalf("me before sign-out: %d", r.Status)
	}
	if r := before.do(t, http.MethodPost, "/api/auth/logout", "op", nil); r.Status != http.StatusOK {
		t.Fatalf("logout: %d %s", r.Status, r.Body)
	}

	restarted := newHarness(t, func(d *server.Deps) {
		d.Store = before.store
		mgr := auth.NewSessionManagerWithKey(time.Hour, harnessSessionKey)
		mgr.UseRevocationStore(before.store.RevokedSessions)
		d.SessionMgr = mgr
	})
	restarted.sessions["op"] = cookie
	if r := restarted.do(t, http.MethodGet, "/api/auth/me", "op", nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("a signed-out cookie on a restarted instance: %d, want 401", r.Status)
	}
	if r := restarted.do(t, http.MethodGet, "/api/auth/me", "viewer", nil); r.Status != http.StatusOK {
		t.Fatalf("a session that never signed out: %d, want 200", r.Status)
	}
}

// flakyRevocations is a revocation store that can be made to fail, as a
// database does during a failover.
type flakyRevocations struct {
	auth.RevocationStore
	failing    atomic.Bool
	writesFail atomic.Bool
	reads      atomic.Int32
}

func (f *flakyRevocations) Revoked(ctx context.Context, digest string, now time.Time) (bool, error) {
	f.reads.Add(1)
	if f.failing.Load() {
		return false, errors.New("store unavailable")
	}
	return f.RevocationStore.Revoked(ctx, digest, now)
}

func (f *flakyRevocations) Revoke(ctx context.Context, digest string, until time.Time) error {
	if f.failing.Load() || f.writesFail.Load() {
		return errors.New("store unavailable")
	}
	return f.RevocationStore.Revoke(ctx, digest, until)
}

func withFlakyRevocations(flaky *flakyRevocations) func(*server.Deps) {
	return func(d *server.Deps) {
		flaky.RevocationStore = d.Store.RevokedSessions
		mgr := auth.NewSessionManagerWithKey(time.Hour, harnessSessionKey)
		mgr.UseRevocationStore(flaky)
		d.SessionMgr = mgr
	}
}

// A request fails closed when the revocation store cannot answer, but an open
// stream treats it as a failed lookup: a short outage must not end every
// terminal at the next sweep.
func TestARevocationStoreOutageDuringASweepLeavesStreamsOpen(t *testing.T) {
	flaky := &flakyRevocations{}
	h := newHarness(t, withFlakyRevocations(flaky), func(d *server.Deps) {
		d.LiveRecheckInterval = 100 * time.Millisecond
	})
	c := openSink(t, h, "op", "c-op")
	expectStillOpen(t, c, "the stream before the outage")

	flaky.failing.Store(true)
	before := flaky.reads.Load()
	if r := h.do(t, http.MethodGet, "/api/auth/me", "op", nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("a request while the store cannot answer: %d, want 401", r.Status)
	}
	// Two or three sweeps, fewer than a periodic check tolerates.
	time.Sleep(250 * time.Millisecond)
	if flaky.reads.Load()-before < 2 {
		t.Fatalf("the sweeps never asked the store (%d reads)", flaky.reads.Load()-before)
	}
	flaky.failing.Store(false)
	expectStillOpen(t, c, "a stream through a short revocation-store outage")
	if r := h.do(t, http.MethodGet, "/api/auth/me", "op", nil); r.Status != http.StatusOK {
		t.Fatalf("a request after the outage: %d, want 200", r.Status)
	}
}

// A sign-out the store did not keep still ends the session here, but the user
// is told it did not take everywhere.
func TestASignOutTheStoreDidNotKeepIsNotReportedAsDone(t *testing.T) {
	flaky := &flakyRevocations{}
	h := newHarness(t, withFlakyRevocations(flaky))
	flaky.writesFail.Store(true)
	r := h.do(t, http.MethodPost, "/api/auth/logout", "op", nil)
	if r.Status != http.StatusInternalServerError {
		t.Fatalf("logout with the store down: %d, want 500", r.Status)
	}
	cleared := false
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == auth.SessionCookieName && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("the failed sign-out left the session cookie in the browser")
	}
	if r := h.do(t, http.MethodGet, "/api/auth/me", "op", nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("the signed-out cookie on this instance: %d, want 401", r.Status)
	}
}
