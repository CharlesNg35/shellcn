package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/session"
)

// openSink opens a stream that stays up until one side closes it.
func openSink(t *testing.T, h *harness, user, connID string) *websocket.Conn {
	t.Helper()
	tok := h.mintTicket(t, user, connID, "tester.sink", nil)
	c, err := h.dialWS(t, user, "/api/connections/"+connID+"/x/tester.sink?ticket="+tok)
	if err != nil {
		t.Fatalf("open as %s: %v", user, err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// endsWithin waits up to d for the server to close the stream and returns
// its close status, or -1 if it is still open.
func endsWithin(c *websocket.Conn, d time.Duration) websocket.StatusCode {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return -1
			}
			return websocket.CloseStatus(err)
		}
	}
}

func expectAccessEnded(t *testing.T, c *websocket.Conn, what string) {
	t.Helper()
	if code := endsWithin(c, 3*time.Second); code != 4403 {
		t.Fatalf("%s: close status %d, want 4403, final (access ended)", what, code)
	}
}

func expectStillOpen(t *testing.T, c *websocket.Conn, what string) {
	t.Helper()
	if code := endsWithin(c, 300*time.Millisecond); code != -1 {
		t.Fatalf("%s ended (status %d)", what, code)
	}
}

func grantView(t *testing.T, h *harness, connID, subject string) string {
	t.Helper()
	r := h.do(t, http.MethodPost, "/api/connections/"+connID+"/grants", "op", strings.NewReader(`{"subjectId":"`+subject+`","access":"view"}`))
	if r.Status != http.StatusCreated {
		t.Fatalf("grant: %d %s", r.Status, r.Body)
	}
	return createConnID(t, r)
}

func TestLosingAccessEndsTheUsersLiveStreams(t *testing.T) {
	t.Run("grant revoked", func(t *testing.T) {
		h := newHarness(t)
		id := grantView(t, h, "c-op", "viewer")
		c := openSink(t, h, "viewer", "c-op")
		owner := openSink(t, h, "op", "c-op")
		if r := h.do(t, http.MethodDelete, "/api/connections/c-op/grants/"+id, "op", nil); r.Status != http.StatusOK {
			t.Fatalf("revoke: %d %s", r.Status, r.Body)
		}
		expectAccessEnded(t, c, "the grantee's stream after the revoke")
		expectStillOpen(t, owner, "the owner's stream")
		if _, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "viewer"}); ok {
			t.Fatal("the grantee's upstream session outlived the revoked grant")
		}
		if _, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "op"}); !ok {
			t.Fatal("the owner's upstream session was closed")
		}
		waitUntil(t, 3*time.Second, func() bool { return deniedRows(t, h, "viewer", "tester.sink") == 1 })
		if n := deniedRows(t, h, "viewer", "tester.sink"); n != 1 {
			t.Fatalf("denied audit rows for the ended stream = %d, want 1", n)
		}
	})
	t.Run("account deactivated", func(t *testing.T) {
		h := newHarness(t)
		grantView(t, h, "c-op", "op2")
		c := openSink(t, h, "op2", "c-op")
		other := openSink(t, h, "op", "c-op")
		if r := h.do(t, http.MethodPost, "/api/admin/users/op2/deactivate", "admin", nil); r.Status != http.StatusOK {
			t.Fatalf("deactivate: %d %s", r.Status, r.Body)
		}
		expectAccessEnded(t, c, "a deactivated user's stream")
		expectStillOpen(t, other, "another user's stream")
		if _, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "op2"}); ok {
			t.Fatal("a deactivated user's upstream session stayed open")
		}
	})
	t.Run("sign-out ends only that browser session's streams", func(t *testing.T) {
		h := newHarness(t)
		signedOut := openSink(t, h, "op", "c-op")
		first := h.sessions["op"]
		h.sessions["op"] = h.sessionMgr.Create("op")
		otherDevice := openSink(t, h, "op", "c-op")
		h.sessions["op"] = first
		if r := h.do(t, http.MethodPost, "/api/auth/logout", "op", nil); r.Status != http.StatusOK {
			t.Fatalf("logout: %d %s", r.Status, r.Body)
		}
		expectAccessEnded(t, signedOut, "a stream of the signed-out browser session")
		expectStillOpen(t, otherDevice, "the same user's stream on another device")
	})
	t.Run("an unrelated change ends nothing", func(t *testing.T) {
		h := newHarness(t)
		grantView(t, h, "c-op", "viewer")
		c := openSink(t, h, "viewer", "c-op")
		id := grantView(t, h, "c-op", "op2")
		if r := h.do(t, http.MethodDelete, "/api/connections/c-op/grants/"+id, "op", nil); r.Status != http.StatusOK {
			t.Fatalf("revoke: %d %s", r.Status, r.Body)
		}
		expectStillOpen(t, c, "a grantee whose own grant stands")
	})
}

func deniedRows(t *testing.T, h *harness, user, event string) int {
	t.Helper()
	resp := h.do(t, http.MethodGet, "/api/admin/users/"+user+"/audit?event="+event, "admin", nil)
	var page struct {
		Items []struct {
			Result string `json:"result"`
		} `json:"items"`
	}
	_ = json.Unmarshal(resp.Body, &page)
	n := 0
	for _, it := range page.Items {
		if it.Result == "denied" {
			n++
		}
	}
	return n
}

// An access change this instance never saw (another instance, a direct store
// edit) still ends the stream at its next periodic check.
func TestAStreamRechecksItsAccessPeriodically(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.LiveRecheckInterval = 50 * time.Millisecond })
	grantView(t, h, "c-op", "viewer")
	c := openSink(t, h, "viewer", "c-op")
	owner := openSink(t, h, "op", "c-op")
	g, err := h.store.Grants.Get(context.Background(), "c-op", "viewer")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.Grants.Delete(context.Background(), g.ID); err != nil {
		t.Fatal(err)
	}
	expectAccessEnded(t, c, "a stream whose grant was removed elsewhere")
	expectStillOpen(t, owner, "the owner's stream")
}
