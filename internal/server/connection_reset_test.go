package server_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/internal/store"
)

func putConnection(t *testing.T, h *harness, id, body string) {
	t.Helper()
	if resp := h.do(t, http.MethodPut, "/api/connections/"+id, "op", strings.NewReader(body)); resp.Status != http.StatusOK {
		t.Fatalf("update: want 200, got %d (%s)", resp.Status, resp.Body)
	}
}

// Saving a name, environment or assistant setting leaves live sessions open;
// only a change to how the connection is reached closes them.
func TestSavingConnectionSettingsClosesSessionsOnlyWhenReachChanges(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections", "op", strings.NewReader(
		`{"name":"keep","protocol":"tester","transport":"direct","config":{"host":"a.local","password":"pw-one"}}`))
	if resp.Status != http.StatusCreated {
		t.Fatalf("create: %d (%s)", resp.Status, resp.Body)
	}
	id := createConnID(t, resp)
	open := func() {
		t.Helper()
		if resp := h.do(t, http.MethodPost, "/api/connections/"+id+"/session", "op", nil); resp.Status != http.StatusOK {
			t.Fatalf("keepalive: %d (%s)", resp.Status, resp.Body)
		}
	}
	sessions := func() int { return h.pluginSessions.Stats().Sessions }
	open()

	putConnection(t, h, id, `{"name":"renamed","transport":"direct","config":{"host":"a.local"},"environment":"prod","aiMode":"read_write"}`)
	if got := sessions(); got != 1 {
		t.Fatalf("after renaming and retagging: sessions = %d, want 1", got)
	}
	putConnection(t, h, id, `{"name":"renamed","transport":"direct","config":{"host":"a.local","password":"pw-one"},"environment":"prod","aiMode":"read_write"}`)
	if got := sessions(); got != 1 {
		t.Fatalf("after re-entering the same password: sessions = %d, want 1", got)
	}

	putConnection(t, h, id, `{"name":"renamed","transport":"direct","config":{"host":"a.local","password":"pw-two"},"environment":"prod","aiMode":"read_write"}`)
	if got := sessions(); got != 0 {
		t.Fatalf("after changing the password: sessions = %d, want 0", got)
	}
	open()
	putConnection(t, h, id, `{"name":"renamed","transport":"direct","config":{"host":"b.local"},"environment":"prod","aiMode":"read_write"}`)
	if got := sessions(); got != 0 {
		t.Fatalf("after changing the host: sessions = %d, want 0", got)
	}
}

// A stream whose session a settings change closed ends with a retryable
// close that says why, so the viewer reconnects with the new settings.
func TestStreamCutBySettingsChangeClosesAsServiceRestart(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections", "op", strings.NewReader(
		`{"name":"cut","protocol":"tester","transport":"direct","config":{"host":"a.local"}}`))
	if resp.Status != http.StatusCreated {
		t.Fatalf("create: %d (%s)", resp.Status, resp.Body)
	}
	id := createConnID(t, resp)
	tok := h.mintTicket(t, "op", id, "tester.ws", nil)
	c, err := h.dialWS(t, "op", "/api/connections/"+id+"/x/tester.ws?ticket="+tok)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	deadline := time.Now().Add(3 * time.Second)
	for h.pluginSessions.Stats().Sessions == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	putConnection(t, h, id, `{"name":"cut","transport":"direct","config":{"host":"b.local"}}`)
	if err := c.Write(ctx, websocket.MessageText, []byte("x")); err != nil {
		t.Fatalf("write: %v", err)
	}
	for err == nil {
		_, _, err = c.Read(ctx)
	}
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != websocket.StatusServiceRestart || !strings.Contains(ce.Reason, "settings changed") {
		t.Fatalf("close = %v, want service restart naming the settings change", err)
	}
}

// A reach change that also ends someone's access must tell that user their
// access ended, never that the settings changed (which they would retry).
func TestAReachChangeThatAlsoEndsAccessClosesWithTheAccessVerdict(t *testing.T) {
	h := newHarness(t)
	grant := grantView(t, h, "c-op", "viewer")
	viewer := openSink(t, h, "viewer", "c-op")
	openSink(t, h, "op", "c-op")
	// Revoked in the store, as another instance would, so only the save's own
	// re-check can notice it.
	if err := h.store.Grants.Delete(context.Background(), grant); err != nil {
		t.Fatal(err)
	}
	putConnection(t, h, "c-op", `{"name":"op","transport":"direct","config":{"host":"moved.local"}}`)
	expectAccessEnded(t, viewer, "the stream of a user who lost access in the same save")
	if _, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "op"}); ok {
		t.Fatal("the reach change left the owner's session open")
	}
}

// gatedProtocolSettings holds the next protocol-settings read, the first step
// of a stream's session acquire, until the test releases it.
type gatedProtocolSettings struct {
	store.ProtocolSettingStore
	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (g *gatedProtocolSettings) List(ctx context.Context) ([]models.ProtocolSetting, error) {
	if g.armed.CompareAndSwap(true, false) {
		close(g.entered)
		<-g.release
	}
	return g.ProtocolSettingStore.List(ctx)
}

// A stream still opening when the save lands registers after the save's own
// access check, then sees the settings moved. A user the save took access
// from must hear that, not be told to reconnect.
func TestAStreamOpeningThroughAReachChangeThatEndsAccessGetsTheAccessVerdict(t *testing.T) {
	gate := &gatedProtocolSettings{entered: make(chan struct{}), release: make(chan struct{})}
	h := newHarness(t, func(d *server.Deps) {
		gate.ProtocolSettingStore = d.Store.ProtocolSettings
		d.Protocols = service.NewProtocolService(gate)
	})
	grant := grantView(t, h, "c-op", "viewer")
	tok := h.mintTicket(t, "viewer", "c-op", "tester.sink", nil)
	gate.armed.Store(true)
	type dialed struct {
		c   *websocket.Conn
		err error
	}
	done := make(chan dialed, 1)
	go func() {
		c, err := h.dialWS(t, "viewer", "/api/connections/c-op/x/tester.sink?ticket="+tok)
		done <- dialed{c, err}
	}()
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream never started acquiring its session")
	}
	if err := h.store.Grants.Delete(context.Background(), grant); err != nil {
		t.Fatal(err)
	}
	putConnection(t, h, "c-op", `{"name":"op","transport":"direct","config":{"host":"moved.local"}}`)
	close(gate.release)
	d := <-done
	if d.err != nil {
		t.Fatalf("dial: %v", d.err)
	}
	expectAccessEnded(t, watchSink(t, d.c), "a stream opening through a save that ended its access")
}

// A stream that never ends on its own (an exec, a log follow, a port-forward)
// must not outlive a reach change: it ran on clients built from settings that
// may no longer be allowed. It ends with the retryable close; another
// connection's stream stays open.
func TestAReachChangeEndsTheConnectionsOpenStreams(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections", "op", strings.NewReader(
		`{"name":"other","protocol":"tester","transport":"direct","config":{"host":"a.local"}}`))
	if resp.Status != http.StatusCreated {
		t.Fatalf("create: %d (%s)", resp.Status, resp.Body)
	}
	moved := openSink(t, h, "op", "c-op")
	other := openSink(t, h, "op", createConnID(t, resp))

	putConnection(t, h, "c-op", `{"name":"op","transport":"direct","config":{"host":"name-only.local"}}`)
	if code := endsWithin(moved, 3*time.Second); code != websocket.StatusServiceRestart {
		t.Fatalf("stream after a reach change: close %d, want %d (service restart)", code, websocket.StatusServiceRestart)
	}
	expectStillOpen(t, other, "another connection's stream")

	again := openSink(t, h, "op", "c-op")
	putConnection(t, h, "c-op", `{"name":"renamed","transport":"direct","config":{"host":"name-only.local"}}`)
	expectStillOpen(t, again, "a stream across a rename")
}

// heldAudit parks the first allowed tester.sink audit write, the last step
// before a stream registers for restarts.
type heldAudit struct {
	store.AuditStore
	armed            atomic.Bool
	entered, release chan struct{}
}

func (h *heldAudit) Append(ctx context.Context, e *models.AuditEntry) error {
	if e.Event == "tester.sink" && e.Result == models.AuditAllowed && h.armed.CompareAndSwap(true, false) {
		close(h.entered)
		<-h.release
	}
	return h.AuditStore.Append(ctx, e)
}

func TestAStreamRegisteredAfterTheRestartScanStillRestarts(t *testing.T) {
	held := &heldAudit{entered: make(chan struct{}), release: make(chan struct{})}
	h := newHarness(t, func(d *server.Deps) {
		held.AuditStore = d.Store.Audit
		d.Audit = audit.NewWriter(held)
	})
	held.armed.Store(true)
	done := make(chan *liveSink, 1)
	go func() { done <- openSink(t, h, "op", "c-op") }()
	select {
	case <-held.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream never reached its allowed audit")
	}
	putConnection(t, h, "c-op", `{"name":"op","transport":"direct","config":{"host":"moved.local"}}`)
	close(held.release)
	if code := endsWithin(<-done, 2*time.Second); code != websocket.StatusServiceRestart {
		t.Fatalf("a stream that opened across a settings change closed with %d, want %d", code, websocket.StatusServiceRestart)
	}
}

// The same gap when the save also took the user's access: the save's access
// check missed the unregistered stream, so it ends with the access verdict,
// not a restart the client would retry into a refusal.
func TestAStreamRegisteredAfterTheRestartScanGetsTheAccessVerdict(t *testing.T) {
	held := &heldAudit{entered: make(chan struct{}), release: make(chan struct{})}
	h := newHarness(t, func(d *server.Deps) {
		held.AuditStore = d.Store.Audit
		d.Audit = audit.NewWriter(held)
	})
	grant := grantView(t, h, "c-op", "viewer")
	held.armed.Store(true)
	done := make(chan *liveSink, 1)
	go func() { done <- openSink(t, h, "viewer", "c-op") }()
	select {
	case <-held.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream never reached its allowed audit")
	}
	if err := h.store.Grants.Delete(context.Background(), grant); err != nil {
		t.Fatal(err)
	}
	putConnection(t, h, "c-op", `{"name":"op","transport":"direct","config":{"host":"moved.local"}}`)
	close(held.release)
	expectAccessEnded(t, <-done, "a stream registering after a save that ended its access")
}

// openHeldSink opens user's stream on c-op and parks it at its allowed audit,
// before it registers; release lets it register.
func openHeldSink(t *testing.T, h *harness, held *heldAudit, user string) (release func() *liveSink) {
	t.Helper()
	held.armed.Store(true)
	done := make(chan *liveSink, 1)
	go func() { done <- openSink(t, h, user, "c-op") }()
	select {
	case <-held.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream never reached its allowed audit")
	}
	return func() *liveSink {
		close(held.release)
		return <-done
	}
}

// A browser session that ended while its stream was still opening is caught
// when the stream registers after a reach change: the stream closes with 4401,
// sign in again, not the access-ended 4403 or a retryable restart, and the end
// is audited as ended with its reason, since nothing was refused.
func TestAStreamRegisteredAfterTheRestartScanOfASignedOutSessionGetsSignInAgain(t *testing.T) {
	held := &heldAudit{entered: make(chan struct{}), release: make(chan struct{})}
	h := newHarness(t, func(d *server.Deps) {
		held.AuditStore = d.Store.Audit
		d.Audit = audit.NewWriter(held)
	})
	grantView(t, h, "c-op", "viewer")
	release := openHeldSink(t, h, held, "viewer")
	if r := h.do(t, http.MethodPost, "/api/auth/logout", "viewer", nil); r.Status != http.StatusOK {
		t.Fatalf("logout: %d %s", r.Status, r.Body)
	}
	putConnection(t, h, "c-op", `{"name":"op","transport":"direct","config":{"host":"moved.local"}}`)
	expectSignInEnded(t, release(), "a stream registering after its session signed out")
	expectEndedNotDenied(t, h, "viewer", "signed out")
}

func expectEndedNotDenied(t *testing.T, h *harness, user, reason string) {
	t.Helper()
	waitUntil(t, time.Second, func() bool { return len(streamAuditErrors(t, h, user, "tester.sink", "ended")) == 1 })
	if got := streamAuditErrors(t, h, user, "tester.sink", "ended"); len(got) != 1 || !strings.Contains(got[0], reason) {
		t.Fatalf("ended audit rows = %q, want one naming %q", got, reason)
	}
	if n := deniedRows(t, h, user, "tester.sink"); n != 0 {
		t.Fatalf("a browser session's end was audited as %d denials", n)
	}
}

// The same for a session that expired while its stream was opening: 4401, and
// the end is audited as ended, not as a refused access.
func TestAStreamRegisteredAfterTheRestartScanOfAnExpiredSessionEndsAsExpired(t *testing.T) {
	held := &heldAudit{entered: make(chan struct{}), release: make(chan struct{})}
	short := auth.NewSessionManager(time.Second)
	h := newHarness(t, func(d *server.Deps) {
		held.AuditStore = d.Store.Audit
		d.Audit = audit.NewWriter(held)
		d.SessionMgr = short
	})
	h.sessions["viewer"] = short.Create("viewer")
	h.sessions["op"] = short.Create("op")
	grantView(t, h, "c-op", "viewer")
	h.sessions["viewer"] = short.Create("viewer")
	release := openHeldSink(t, h, held, "viewer")
	time.Sleep(1200 * time.Millisecond)
	h.sessions["op"] = short.Create("op")
	putConnection(t, h, "c-op", `{"name":"op","transport":"direct","config":{"host":"moved.local"}}`)
	expectSignInEnded(t, release(), "a stream registering after its session expired")
	h.sessions["admin"] = short.Create("admin")
	expectEndedNotDenied(t, h, "viewer", "session expired")
}
