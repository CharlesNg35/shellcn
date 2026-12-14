package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/internal/store"
)

// liveSink is a stream that stays up until one side closes it; a single reader
// reports how the server closed it. (A read that times out would itself close
// the socket, so the tests never poll it with a deadline.)
type liveSink struct {
	closed chan websocket.StatusCode
}

func openSink(t *testing.T, h *harness, user, connID string) *liveSink {
	t.Helper()
	tok := h.mintTicket(t, user, connID, "tester.sink", nil)
	c, err := h.dialWS(t, user, "/api/connections/"+connID+"/x/tester.sink?ticket="+tok)
	if err != nil {
		t.Fatalf("open as %s: %v", user, err)
	}
	return watchSink(t, c)
}

func watchSink(t *testing.T, c *websocket.Conn) *liveSink {
	t.Helper()
	t.Cleanup(func() { _ = c.CloseNow() })
	s := &liveSink{closed: make(chan websocket.StatusCode, 1)}
	go func() {
		for {
			if _, _, err := c.Read(context.Background()); err != nil {
				s.closed <- websocket.CloseStatus(err)
				return
			}
		}
	}()
	return s
}

// endsWithin waits up to d for the server to close the stream and returns
// its close status, or -1 if it is still open.
func endsWithin(s *liveSink, d time.Duration) websocket.StatusCode {
	select {
	case code := <-s.closed:
		s.closed <- code
		return code
	case <-time.After(d):
		return -1
	}
}

func expectAccessEnded(t *testing.T, s *liveSink, what string) {
	t.Helper()
	if code := endsWithin(s, 3*time.Second); code != 4403 {
		t.Fatalf("%s: close status %d, want 4403, final (access ended)", what, code)
	}
}

// expectSignInEnded wants 4401: the browser session that opened the stream
// ended, so it reopens only after signing in again.
func expectSignInEnded(t *testing.T, s *liveSink, what string) {
	t.Helper()
	if code := endsWithin(s, 3*time.Second); code != 4401 {
		t.Fatalf("%s: close status %d, want 4401, final (sign in again)", what, code)
	}
}

func expectStillOpen(t *testing.T, s *liveSink, what string) {
	t.Helper()
	if code := endsWithin(s, 300*time.Millisecond); code != -1 {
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
		// The recheck ends the streams first, then closes the sessions they lost.
		if !waitUntil(t, 3*time.Second, func() bool {
			_, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "viewer"})
			return !ok
		}) {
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
		if !waitUntil(t, 3*time.Second, func() bool {
			_, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "op2"})
			return !ok
		}) {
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
		expectSignInEnded(t, signedOut, "a stream of the signed-out browser session")
		expectEndedNotDenied(t, h, "op", "signed out")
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
	return streamAuditRows(t, h, user, event, "denied")
}

func streamAuditRows(t *testing.T, h *harness, user, event, result string) int {
	t.Helper()
	return len(streamAuditErrors(t, h, user, event, result))
}

// streamAuditErrors returns the error detail of user's event rows with result.
func streamAuditErrors(t *testing.T, h *harness, user, event, result string) []string {
	t.Helper()
	resp := h.do(t, http.MethodGet, "/api/admin/users/"+user+"/audit?event="+event, "admin", nil)
	var page struct {
		Items []struct {
			Result string `json:"result"`
			Error  string `json:"error"`
		} `json:"items"`
	}
	_ = json.Unmarshal(resp.Body, &page)
	var errs []string
	for _, it := range page.Items {
		if it.Result == result {
			errs = append(errs, it.Error)
		}
	}
	return errs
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
	// No trigger saw the change, so the stream's own check is what closes the
	// session: the same path covers a session acquired after a revoke's scan.
	if !waitUntil(t, 3*time.Second, func() bool {
		_, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "viewer"})
		return !ok
	}) {
		t.Fatal("the grantee's upstream session outlived a grant removed elsewhere")
	}
	if _, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "op"}); !ok {
		t.Fatal("the owner's upstream session was closed")
	}
}

// A password change is how a user evicts someone holding a copy of their
// cookie: every older browser session is refused from then on, and so must be
// every stream such a session opened. The changing browser's new session keeps
// working.
func TestAPasswordChangeEndsTheStreamsOfOlderSessions(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	hash, _ := auth.HashPassword("old-secret")
	if err := h.store.Users.Create(ctx, &models.User{ID: "pw-op", Username: "pwop", Roles: []models.Role{models.RoleOperator}}, hash); err != nil {
		t.Fatal(err)
	}
	_ = h.store.Connections.Create(ctx, &models.Connection{ID: "c-pw", Name: "pw", Protocol: "tester", OwnerID: "pw-op", Transport: "direct"})

	mine := h.sessionMgr.Create("pw-op")
	h.sessions["pw-op"] = h.sessionMgr.Create("pw-op")
	stolen := openSink(t, h, "pw-op", "c-pw")

	h.sessions["pw-op"] = mine
	r := h.do(t, http.MethodPost, "/api/auth/me/password", "pw-op",
		strings.NewReader(`{"currentPassword":"old-secret","newPassword":"new-secret-123"}`))
	if r.Status != http.StatusOK {
		t.Fatalf("change password: %d %s", r.Status, r.Body)
	}
	expectSignInEnded(t, stolen, "a stream of a session the password change invalidated")
	expectEndedNotDenied(t, h, "pw-op", "password changed")

	updated, _ := h.store.Users.GetByID(ctx, "pw-op")
	h.sessions["pw-op"] = h.sessionMgr.Create("pw-op", updated.SessionVersion)
	fresh := openSink(t, h, "pw-op", "c-pw")
	expectStillOpen(t, fresh, "a stream of the session the change issued")
}

func TestDeletingAConnectionEndsItsStreamsWithTheAccessVerdict(t *testing.T) {
	h := newHarness(t)
	grantView(t, h, "c-op", "viewer")
	grantee := openSink(t, h, "viewer", "c-op")
	owner := openSink(t, h, "op", "c-op")
	if r := h.do(t, http.MethodDelete, "/api/connections/c-op", "op", nil); r.Status != http.StatusOK {
		t.Fatalf("delete: %d %s", r.Status, r.Body)
	}
	expectAccessEnded(t, grantee, "the grantee's stream on a deleted connection")
	expectAccessEnded(t, owner, "the owner's stream on a deleted connection")
	waitUntil(t, 3*time.Second, func() bool { return deniedRows(t, h, "op", "tester.sink") == 1 })
	if n := deniedRows(t, h, "op", "tester.sink"); n != 1 {
		t.Fatalf("denied audit rows for the owner's ended stream = %d, want 1", n)
	}
}

// flakyUsers fails the lookups of one user while down is set, as a database
// failover would, and leaves the requests of everyone else working.
type flakyUsers struct {
	store.UserStore
	id   string
	down atomic.Bool
}

func (f *flakyUsers) GetByID(ctx context.Context, id string) (models.User, error) {
	if f.down.Load() && id == f.id {
		return models.User{}, errors.New("database is failing over")
	}
	return f.UserStore.GetByID(ctx, id)
}

func TestTheStoreFailingKeepsStreamsBrieflyThenEndsThem(t *testing.T) {
	const every = 100 * time.Millisecond
	var users *flakyUsers
	h := newHarness(t, func(d *server.Deps) {
		d.LiveRecheckInterval = every
		users = &flakyUsers{UserStore: d.Store.Users, id: "op"}
		d.Store.Users = users
	})
	c := openSink(t, h, "op", "c-op")
	time.Sleep(every / 2)
	users.down.Store(true)
	expectStillOpen(t, c, "a stream during a short store outage")
	start := time.Now()
	expectAccessEnded(t, c, "a stream whose access could not be verified for five checks")
	if waited := time.Since(start); waited > 2*time.Second {
		t.Fatalf("ended %v after the outage began, want about five checks", waited)
	}
	users.down.Store(false)
	waitUntil(t, 3*time.Second, func() bool { return deniedRows(t, h, "op", "tester.sink") == 1 })
	if n := deniedRows(t, h, "op", "tester.sink"); n != 1 {
		t.Fatalf("denied audit rows = %d, want exactly one", n)
	}
}

// An admin action has just changed who may use what, so a check it triggers
// fails closed when the store cannot answer.
func TestATriggeredCheckFailsClosedWhenTheStoreCannotAnswer(t *testing.T) {
	var users *flakyUsers
	h := newHarness(t, func(d *server.Deps) {
		users = &flakyUsers{UserStore: d.Store.Users, id: "viewer"}
		d.Store.Users = users
	})
	id := grantView(t, h, "c-op", "viewer")
	c := openSink(t, h, "viewer", "c-op")
	expectStillOpen(t, c, "the grantee's stream before the revoke")
	users.down.Store(true)
	defer users.down.Store(false)
	if r := h.do(t, http.MethodDelete, "/api/connections/c-op/grants/"+id, "op", nil); r.Status != http.StatusOK {
		t.Fatalf("revoke: %d %s", r.Status, r.Body)
	}
	expectAccessEnded(t, c, "a revoked grantee's stream while the store fails")
}

// hangingUsers never answers lookups of one user while hung, and ignores the
// caller's context, as a stuck connection to the database would.
type hangingUsers struct {
	store.UserStore
	id      string
	hung    atomic.Bool
	release chan struct{}
}

func (h *hangingUsers) GetByID(ctx context.Context, id string) (models.User, error) {
	if h.hung.Load() && id == h.id {
		<-h.release
	}
	return h.UserStore.GetByID(ctx, id)
}

func hangingHarness(t *testing.T, hungUser string, every time.Duration) (*harness, *hangingUsers) {
	t.Helper()
	var users *hangingUsers
	h := newHarness(t, func(d *server.Deps) {
		d.LiveRecheckInterval = every
		d.LiveRecheckTimeout = 90 * time.Millisecond
		users = &hangingUsers{UserStore: d.Store.Users, id: hungUser, release: make(chan struct{})}
		d.Store.Users = users
	})
	t.Cleanup(func() { close(users.release) })
	return h, users
}

func TestAHangingStoreReadDoesNotStallOtherUsersRevocations(t *testing.T) {
	h, users := hangingHarness(t, "op", 40*time.Millisecond)
	id := grantView(t, h, "c-op", "viewer")
	hung := openSink(t, h, "op", "c-op")
	revoked := openSink(t, h, "viewer", "c-op")
	expectStillOpen(t, revoked, "the grantee's stream before the revoke")
	users.hung.Store(true)
	// Revoked straight in the store: only the periodic sweep can see it.
	if err := h.store.Grants.Delete(context.Background(), id); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	expectAccessEnded(t, revoked, "a revoked grantee's stream while another user's read hangs")
	expectAccessEnded(t, hung, "a stream whose access could not be read for five sweeps")
	// The session that stream used fails the same check, so it closes too.
	if !waitUntil(t, 3*time.Second, func() bool {
		_, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "op"})
		return !ok
	}) {
		t.Fatal("the session of a stream ended for unreadable access stayed open")
	}
}

func TestATriggeredCheckEndsWhenTheStoreHangs(t *testing.T) {
	h, users := hangingHarness(t, "viewer", time.Hour)
	id := grantView(t, h, "c-op", "viewer")
	c := openSink(t, h, "viewer", "c-op")
	expectStillOpen(t, c, "the grantee's stream before the revoke")
	users.hung.Store(true)
	if r := h.do(t, http.MethodDelete, "/api/connections/c-op/grants/"+id, "op", nil); r.Status != http.StatusOK {
		t.Fatalf("revoke: %d %s", r.Status, r.Body)
	}
	expectAccessEnded(t, c, "a revoked grantee's stream while its user's read hangs")
}

func TestRevokingASharedCredentialEndsTheConnectionsThatSignInWithIt(t *testing.T) {
	h := newHarness(t)
	credID := createCredID(t, h, "op", `{"name":"shared","kind":"db_password","values":{"username":"app","password":"v"}}`)
	r := h.do(t, http.MethodPost, "/api/credentials/"+credID+"/grants", "op", strings.NewReader(`{"subjectId":"op2","access":"view"}`))
	if r.Status != http.StatusCreated {
		t.Fatalf("share credential: %d %s", r.Status, r.Body)
	}
	credGrantID := createConnID(t, r)
	newConn := func(owner, config string) string {
		r := h.do(t, http.MethodPost, "/api/connections", owner, strings.NewReader(`{"name":"`+owner+`-conn","protocol":"tester","config":{"host":"h"`+config+`}}`))
		if r.Status != http.StatusCreated {
			t.Fatalf("create connection: %d %s", r.Status, r.Body)
		}
		return createConnID(t, r)
	}
	borrowed := newConn("op2", `,"credential_id":"`+credID+`"`)
	unrelated := newConn("op2", "")
	ownersOwn := newConn("op", `,"credential_id":"`+credID+`"`)
	grantView(t, h, ownersOwn, "viewer")
	if r := h.do(t, http.MethodPost, "/api/connections/"+borrowed+"/grants", "op2", strings.NewReader(`{"subjectId":"viewer","access":"view"}`)); r.Status != http.StatusCreated {
		t.Fatalf("grant borrowed: %d %s", r.Status, r.Body)
	}

	holder := openSink(t, h, "op2", borrowed)
	sharedWith := openSink(t, h, "viewer", borrowed)
	elsewhere := openSink(t, h, "op2", unrelated)
	owner := openSink(t, h, "op", ownersOwn)
	expectStillOpen(t, holder, "the holder's stream before the revoke")

	if r := h.do(t, http.MethodDelete, "/api/credentials/"+credID+"/grants/"+credGrantID, "op", nil); r.Status != http.StatusOK {
		t.Fatalf("revoke credential: %d %s", r.Status, r.Body)
	}
	expectAccessEnded(t, holder, "the stream of a connection whose credential was unshared")
	expectAccessEnded(t, sharedWith, "a grantee's stream on that connection")
	expectStillOpen(t, elsewhere, "the holder's stream on a connection without the credential")
	expectStillOpen(t, owner, "the credential owner's own connection")
	if !waitUntil(t, 3*time.Second, func() bool {
		_, ok := h.pluginSessions.Status(session.Key{ConnectionID: borrowed, ActorScope: "op2"})
		return !ok
	}) {
		t.Fatal("the upstream session signed in with the unshared credential stayed open")
	}
	if _, ok := h.pluginSessions.Status(session.Key{ConnectionID: unrelated, ActorScope: "op2"}); !ok {
		t.Fatal("an unrelated upstream session was closed")
	}
	waitUntil(t, 3*time.Second, func() bool { return deniedRows(t, h, "op2", "tester.sink") == 1 })
	if n := deniedRows(t, h, "op2", "tester.sink"); n != 1 {
		t.Fatalf("denied audit rows for the holder's ended stream = %d, want 1", n)
	}
}

// The revoke's own scan finds only streams already open; one whose dial was in
// flight registers after it and must still end at its first check.
func TestACredentialUnsharedMidDialEndsTheStreamItOpened(t *testing.T) {
	h := newHarness(t)
	credID := createCredID(t, h, "op", `{"name":"shared","kind":"db_password","values":{"username":"app","password":"v"}}`)
	r := h.do(t, http.MethodPost, "/api/credentials/"+credID+"/grants", "op", strings.NewReader(`{"subjectId":"op2","access":"view"}`))
	if r.Status != http.StatusCreated {
		t.Fatalf("share credential: %d %s", r.Status, r.Body)
	}
	shareID := createConnID(t, r)
	r = h.do(t, http.MethodPost, "/api/connections", "op2", strings.NewReader(`{"name":"borrowed","protocol":"tester","config":{"host":"h","credential_id":"`+credID+`"}}`))
	if r.Status != http.StatusCreated {
		t.Fatalf("create connection: %d %s", r.Status, r.Body)
	}
	connID := createConnID(t, r)

	held := heldDial{entered: make(chan struct{}), release: make(chan struct{})}
	heldDials.Store(connID, held)
	t.Cleanup(func() { heldDials.Delete(connID) })
	tok := h.mintTicket(t, "op2", connID, "tester.sink", nil)
	type dialed struct {
		c   *websocket.Conn
		err error
	}
	done := make(chan dialed, 1)
	go func() {
		c, err := h.dialWS(t, "op2", "/api/connections/"+connID+"/x/tester.sink?ticket="+tok)
		done <- dialed{c, err}
	}()

	// The connector has resolved the credential; the plugin is still dialing.
	select {
	case <-held.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the dial never reached the plugin")
	}
	if r := h.do(t, http.MethodDelete, "/api/credentials/"+credID+"/grants/"+shareID, "op", nil); r.Status != http.StatusOK {
		t.Fatalf("revoke credential: %d %s", r.Status, r.Body)
	}
	// Let the revoke's scan run to its end while the dial is still held.
	time.Sleep(200 * time.Millisecond)
	close(held.release)
	d := <-done
	if d.err != nil {
		t.Fatalf("dial: %v", d.err)
	}
	expectAccessEnded(t, watchSink(t, d.c), "a stream whose dial was in flight when its credential was unshared")
}

// A credential unshared on another instance, or straight in the store, fires
// no trigger here; the periodic check still ends the streams that use it.
func TestTheSweepEndsStreamsWhoseCredentialWasUnsharedElsewhere(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.LiveRecheckInterval = 50 * time.Millisecond })
	credID := createCredID(t, h, "op", `{"name":"shared","kind":"db_password","values":{"username":"app","password":"v"}}`)
	r := h.do(t, http.MethodPost, "/api/credentials/"+credID+"/grants", "op", strings.NewReader(`{"subjectId":"op2","access":"view"}`))
	if r.Status != http.StatusCreated {
		t.Fatalf("share credential: %d %s", r.Status, r.Body)
	}
	shareID := createConnID(t, r)
	r = h.do(t, http.MethodPost, "/api/connections", "op2", strings.NewReader(`{"name":"borrowed","protocol":"tester","config":{"host":"h","credential_id":"`+credID+`"}}`))
	if r.Status != http.StatusCreated {
		t.Fatalf("create connection: %d %s", r.Status, r.Body)
	}
	c := openSink(t, h, "op2", createConnID(t, r))
	expectStillOpen(t, c, "the holder's stream while the credential is shared")
	if err := h.store.CredentialGrants.Delete(context.Background(), shareID); err != nil {
		t.Fatalf("delete credential grant: %v", err)
	}
	expectAccessEnded(t, c, "a stream whose credential was unshared elsewhere")
}

// A plugin session signed in with a borrowed credential serves every route
// without signing in again, so with no stream open the sweep still has to end
// it once the credential is unshared elsewhere.
func TestTheSweepClosesASessionWhoseCredentialWasUnsharedElsewhere(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.LiveRecheckInterval = 50 * time.Millisecond })
	credID := createCredID(t, h, "op", `{"name":"shared","kind":"db_password","values":{"username":"app","password":"v"}}`)
	r := h.do(t, http.MethodPost, "/api/credentials/"+credID+"/grants", "op", strings.NewReader(`{"subjectId":"op2","access":"view"}`))
	if r.Status != http.StatusCreated {
		t.Fatalf("share credential: %d %s", r.Status, r.Body)
	}
	shareID := createConnID(t, r)
	r = h.do(t, http.MethodPost, "/api/connections", "op2", strings.NewReader(`{"name":"borrowed","protocol":"tester","config":{"host":"h","credential_id":"`+credID+`"}}`))
	if r.Status != http.StatusCreated {
		t.Fatalf("create connection: %d %s", r.Status, r.Body)
	}
	connID := createConnID(t, r)
	if r := h.do(t, http.MethodGet, "/api/connections/"+connID+"/x/tester.list", "op2", nil); r.Status != http.StatusOK {
		t.Fatalf("route before the revoke: %d %s", r.Status, r.Body)
	}
	key := session.Key{ConnectionID: connID, ActorScope: "op2"}
	if !slices.Contains(h.pluginSessions.Keys(), key) {
		t.Fatal("the route opened no plugin session")
	}
	if err := h.store.CredentialGrants.Delete(context.Background(), shareID); err != nil {
		t.Fatalf("delete credential grant: %v", err)
	}
	if !waitUntil(t, 3*time.Second, func() bool { return !slices.Contains(h.pluginSessions.Keys(), key) }) {
		t.Fatal("a session signed in with an unshared credential is still open")
	}
	if r := h.do(t, http.MethodGet, "/api/connections/"+connID+"/x/tester.list", "op2", nil); r.Status == http.StatusOK {
		t.Fatalf("a route after the revoke: %d, want it refused", r.Status)
	}
}

// A stream outliving the browser session that opened it would keep a shell
// open for someone who could no longer even load the page. It ends at the
// session's expiry with 4401, which viewers treat as "sign in again".
func TestAStreamEndsWhenTheBrowserSessionThatOpenedItExpires(t *testing.T) {
	short := auth.NewSessionManager(1500 * time.Millisecond)
	h := newHarness(t, func(d *server.Deps) { d.SessionMgr = short })
	h.sessions["op"] = short.Create("op")
	c := openSink(t, h, "op", "c-op")
	expectStillOpen(t, c, "a stream before its session expires")
	expectSignInEnded(t, c, "a stream whose session expired")
	// The audit is read through a fresh admin session, as the old ones expired.
	// An expiry is the session running its course, not a refused access.
	h.sessions["admin"] = short.Create("admin")
	waitUntil(t, time.Second, func() bool { return streamAuditRows(t, h, "op", "tester.sink", "ended") == 1 })
	if n := streamAuditRows(t, h, "op", "tester.sink", "ended"); n != 1 {
		t.Fatalf("ended audit rows for the expired stream = %d, want 1", n)
	}
	if n := deniedRows(t, h, "op", "tester.sink"); n != 0 {
		t.Fatalf("an expiry was audited as %d denials", n)
	}
}

// A stream closed before its session expires leaves its expiry timer stopped:
// nothing is audited for it when the session would have expired.
func TestAStreamClosedBeforeItsSessionExpiresRecordsNothingAtExpiry(t *testing.T) {
	short := auth.NewSessionManager(1200 * time.Millisecond)
	h := newHarness(t, func(d *server.Deps) { d.SessionMgr = short })
	h.sessions["op"] = short.Create("op")
	tok := h.mintTicket(t, "op", "c-op", "tester.sink", nil)
	c, err := h.dialWS(t, "op", "/api/connections/c-op/x/tester.sink?ticket="+tok)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if err := c.Close(websocket.StatusNormalClosure, "done"); err != nil {
		t.Fatalf("close: %v", err)
	}
	time.Sleep(1800 * time.Millisecond)
	h.sessions["admin"] = short.Create("admin")
	for _, result := range []string{"ended", "denied"} {
		if n := streamAuditRows(t, h, "op", "tester.sink", result); n != 0 {
			t.Fatalf("%d %s audit rows for a stream that closed before its session expired", n, result)
		}
	}
}
