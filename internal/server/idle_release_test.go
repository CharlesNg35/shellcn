package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type spareHolder struct {
	released atomic.Int32
	closed   atomic.Bool
}

func (s *spareHolder) HealthCheck(context.Context) error { return nil }
func (s *spareHolder) OpenChannel(context.Context, plugin.ChannelRequest) (plugin.Channel, error) {
	return nil, plugin.ErrNotFound
}
func (s *spareHolder) Close() error { s.closed.Store(true); return nil }
func (s *spareHolder) ReleaseIdle() { s.released.Add(1) }

func holdSpare(t *testing.T, h *harness, connID, userID string) *spareHolder {
	t.Helper()
	s := &spareHolder{}
	_, err := h.pluginSessions.Acquire(context.Background(), session.Key{ConnectionID: connID, ActorScope: userID}, userID,
		func(context.Context) (plugin.Session, error) { return s, nil })
	if err != nil {
		t.Fatalf("acquire %s/%s: %v", connID, userID, err)
	}
	return s
}

func released(s *spareHolder) bool { return s.released.Load() > 0 || s.closed.Load() }

func TestSpareConnectionsAreReleasedWhenAccessMayHaveChanged(t *testing.T) {
	ok := func(t *testing.T, r apiResp) {
		t.Helper()
		if r.Status != http.StatusOK && r.Status != http.StatusCreated {
			t.Fatalf("status %d: %s", r.Status, r.Body)
		}
	}
	t.Run("sign-out releases only that user's", func(t *testing.T) {
		h := newHarness(t)
		mine, theirs := holdSpare(t, h, "c-op", "op"), holdSpare(t, h, "c-op", "op2")
		ok(t, h.do(t, http.MethodPost, "/api/auth/logout", "op", nil))
		if !released(mine) || released(theirs) {
			t.Fatalf("op's released=%v, op2's released=%v", released(mine), released(theirs))
		}
	})
	t.Run("deactivation", func(t *testing.T) {
		h := newHarness(t)
		s, other := holdSpare(t, h, "c-op", "op2"), holdSpare(t, h, "c-op", "op")
		ok(t, h.do(t, http.MethodPost, "/api/admin/users/op2/deactivate", "admin", nil))
		if !released(s) || released(other) {
			t.Fatalf("deactivated=%v, other=%v", released(s), released(other))
		}
	})
	t.Run("role change", func(t *testing.T) {
		h := newHarness(t)
		s := holdSpare(t, h, "c-op", "op2")
		ok(t, h.do(t, http.MethodPut, "/api/admin/users/op2", "admin",
			strings.NewReader(`{"email":"op2@example.com","displayName":"op2","role":"viewer"}`)))
		if !released(s) {
			t.Fatal("a user whose role changed kept a spare")
		}
	})
	t.Run("connection grant revoked", func(t *testing.T) {
		h := newHarness(t)
		r := h.do(t, http.MethodPost, "/api/connections/c-op/grants", "op", strings.NewReader(`{"subjectId":"viewer","access":"view"}`))
		ok(t, r)
		grantID := createConnID(t, r)
		s, elsewhere := holdSpare(t, h, "c-op", "viewer"), holdSpare(t, h, "c-view", "viewer")
		ok(t, h.do(t, http.MethodDelete, "/api/connections/c-op/grants/"+grantID, "op", nil))
		if !released(s) || released(elsewhere) {
			t.Fatalf("on the connection=%v, elsewhere=%v", released(s), released(elsewhere))
		}
	})
	t.Run("credential rotated", func(t *testing.T) {
		h := newHarness(t)
		id := createCredID(t, h, "op", `{"name":"pw","kind":"db_password","values":{"username":"a","password":"one"}}`)
		s := holdSpare(t, h, "c-view", "viewer")
		ok(t, h.do(t, http.MethodPut, "/api/credentials/"+id, "op",
			strings.NewReader(`{"name":"pw","kind":"db_password","values":{"username":"a","password":"two"}}`)))
		if !released(s) {
			t.Fatal("a rotated credential left a spare dialled with the old one")
		}
	})
	t.Run("credential grant revoked", func(t *testing.T) {
		h := newHarness(t)
		id := createCredID(t, h, "op", `{"name":"pw","kind":"db_password","values":{"username":"a","password":"one"}}`)
		r := h.do(t, http.MethodPost, "/api/credentials/"+id+"/grants", "op", strings.NewReader(`{"subjectId":"viewer","access":"view"}`))
		ok(t, r)
		grantID := createConnID(t, r)
		s := holdSpare(t, h, "c-view", "viewer")
		ok(t, h.do(t, http.MethodDelete, "/api/credentials/"+id+"/grants/"+grantID, "op", nil))
		if !released(s) {
			t.Fatal("a revoked credential grant left a spare")
		}
	})
	t.Run("connection edit closes the session and its spare", func(t *testing.T) {
		h := newHarness(t)
		s := holdSpare(t, h, "c-op", "op")
		ok(t, h.do(t, http.MethodPut, "/api/connections/c-op", "op", strings.NewReader(`{"name":"renamed","config":{"host":"h"}}`)))
		if !s.closed.Load() {
			t.Fatal("an edited connection kept its session, and with it a spare dialled with the old config")
		}
	})
}

// A spare upstream connection is only handed over inside a stream handler, so
// every open that could take one, the second on a live session included, must
// leave its own allowed audit row.
func TestEveryStreamOpenOnALiveSessionIsAudited(t *testing.T) {
	h := newHarness(t)
	const route = "internal.metrics"
	for i := range 2 {
		tok := h.mintTicket(t, "op", "c-internal", route, nil)
		c, err := h.dialWS(t, "op", "/api/connections/c-internal/x/"+route+"?ticket="+tok)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _, err = c.Read(ctx)
		cancel()
		if err != nil {
			t.Fatalf("open %d: first frame: %v", i, err)
		}
		_ = c.Close(websocket.StatusNormalClosure, "")
	}
	if got := h.pluginSessions.Stats().Sessions; got != 1 {
		t.Fatalf("sessions = %d, both opens should share one", got)
	}
	allowed := 0
	waitUntil(t, 5*time.Second, func() bool {
		resp := h.do(t, http.MethodGet, "/api/admin/users/op/audit?event="+route, "admin", nil)
		var page struct {
			Items []struct {
				Result string `json:"result"`
			} `json:"items"`
		}
		_ = json.Unmarshal(resp.Body, &page)
		allowed = 0
		for _, it := range page.Items {
			if it.Result == "allowed" {
				allowed++
			}
		}
		return allowed == 2
	})
	if allowed != 2 {
		t.Fatalf("allowed rows = %d, want one per open", allowed)
	}
}
