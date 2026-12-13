package server_test

import (
	"net/http"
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
