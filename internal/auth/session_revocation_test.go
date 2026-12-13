package auth_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/store"
)

var revocationKey = []byte("revocation-test-key-0123456789abcdef")

func openStore(t *testing.T, path string) *store.Store {
	t.Helper()
	st, err := store.Open(store.Config{Driver: store.DriverSQLite, DSN: path})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return st
}

func TestASignOutSurvivesARestartOfTheProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shellcn.db")
	first := openStore(t, path)
	mgr := auth.NewSessionManagerWithKey(time.Hour, revocationKey)
	mgr.UseRevocationStore(first.RevokedSessions)
	signedOut := mgr.Create("u")
	kept := mgr.Create("u")
	if err := mgr.Destroy(signedOut.ID); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second := openStore(t, path)
	t.Cleanup(func() { _ = second.Close() })
	restarted := auth.NewSessionManagerWithKey(time.Hour, revocationKey)
	restarted.UseRevocationStore(second.RevokedSessions)
	if _, ok := restarted.Get(signedOut.ID); ok {
		t.Fatal("a signed-out session works again after a restart")
	}
	if _, ok := restarted.Get(kept.ID); !ok {
		t.Fatal("a session that never signed out stopped working")
	}
}

type failingRevocations struct{}

func (failingRevocations) Revoke(context.Context, string, time.Time) error { return errors.New("down") }

func (failingRevocations) Revoked(context.Context, string, time.Time) (bool, error) {
	return false, errors.New("down")
}
func (failingRevocations) DeleteExpired(context.Context, time.Time) (int64, error) { return 0, nil }

func TestASignOutTheStoreCannotConfirmIsNotTrusted(t *testing.T) {
	mgr := auth.NewSessionManagerWithKey(time.Hour, revocationKey)
	mgr.UseRevocationStore(failingRevocations{})
	sess := mgr.Create("u")
	if _, ok := mgr.Get(sess.ID); ok {
		t.Fatal("a session was accepted while the revocation store could not answer")
	}
	if _, err := mgr.RevokedDigest(context.Background(), auth.SessionDigest(sess.ID)); err == nil {
		t.Fatal("a store that cannot answer was reported as an answer")
	}
	if err := mgr.Destroy(sess.ID); err == nil {
		t.Fatal("a sign-out the store did not keep reported success")
	}
}

func TestPruneDropsOnlyExpiredSignOuts(t *testing.T) {
	st := store.NewMemory()
	mgr := auth.NewSessionManagerWithKey(time.Hour, revocationKey)
	mgr.UseRevocationStore(st.RevokedSessions)
	sess := mgr.Create("u")
	if err := mgr.Destroy(sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Prune(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, ok := mgr.Get(sess.ID); ok {
		t.Fatal("pruning dropped a sign-out that has not expired")
	}
	if err := mgr.Prune(context.Background(), time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.RevokedSessions.Revoked(context.Background(), auth.SessionDigest(sess.ID), time.Now().Add(-time.Minute)); ok {
		t.Fatal("pruning kept an expired sign-out in the store")
	}
}

type countingRevocations struct {
	auth.RevocationStore
	writes int
}

func (c *countingRevocations) Revoke(ctx context.Context, digest string, until time.Time) error {
	c.writes++
	return c.RevocationStore.Revoke(ctx, digest, until)
}

// A stale cookie is revoked again on every request that carries it; only the
// first may cost a store write.
func TestRevokingTheSameSessionAgainWritesNothing(t *testing.T) {
	counting := &countingRevocations{RevocationStore: store.NewMemory().RevokedSessions}
	mgr := auth.NewSessionManagerWithKey(time.Hour, revocationKey)
	mgr.UseRevocationStore(counting)
	sess := mgr.Create("u")
	for range 5 {
		if err := mgr.Destroy(sess.ID); err != nil {
			t.Fatal(err)
		}
	}
	if counting.writes != 1 {
		t.Fatalf("%d store writes for one sign-out, want 1", counting.writes)
	}
}
