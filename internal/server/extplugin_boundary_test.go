package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/extplugin"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const boundaryFingerprint = "SHA256:boundary"

// buildBoundaryPlugin compiles the test plugin into a fresh plugins directory;
// ldflags picks the variant (an older protocol for the refusal test).
func buildBoundaryPlugin(t *testing.T, ldflags string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "shellcn-plugin-boundary")
	args := []string{"build", "-o", bin}
	if ldflags != "" {
		args = append(args, "-ldflags", ldflags)
	}
	if out, err := exec.Command("go", append(args, "./testdata/boundaryplugin")...).CombinedOutput(); err != nil {
		t.Fatalf("build boundary plugin: %v\n%s", err, out)
	}
	return dir
}

// newBoundaryHarness runs the gateway with the boundary plugin loaded as a
// real subprocess, plus a pinned and an unpinned connection to it.
func newBoundaryHarness(t *testing.T) *harness {
	t.Helper()
	dir := buildBoundaryPlugin(t, "")
	h := newHarness(t, func(d *server.Deps) {
		m := extplugin.NewManager(dir)
		t.Cleanup(m.Close)
		if err := m.LoadAll(context.Background(), d.Plugins); err != nil {
			t.Fatalf("load boundary plugin: %v", err)
		}
		d.ExtPlugins, d.PluginsDir = m, dir
	})
	ctx := context.Background()
	for id, pin := range map[string]string{"c-bnd": boundaryFingerprint, "c-bnd-new": ""} {
		_ = h.store.Connections.Create(ctx, &models.Connection{
			ID: id, Name: "boundary-" + id, Protocol: "boundary", OwnerID: "op", Transport: "direct",
			Config: map[string]any{"host": "127.0.0.1:1", "pin": pin},
		})
	}
	return h
}

func decodeError(t *testing.T, body []byte) (msg string, fields []plugin.FieldError) {
	t.Helper()
	var env struct {
		Error  string              `json:"error"`
		Fields []plugin.FieldError `json:"fields"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode error envelope: %v (%s)", err, body)
	}
	return env.Error, env.Fields
}

func TestExternalPluginBoundary(t *testing.T) {
	h := newBoundaryHarness(t)

	t.Run("registers with its probe and capabilities", func(t *testing.T) {
		resp := h.do(t, http.MethodGet, "/api/plugins/boundary", "op", nil)
		if resp.Status != http.StatusOK || !strings.Contains(string(resp.Body), `"probe":{"label":"Fetch fingerprint"`) {
			t.Fatalf("projection: %d %s", resp.Status, resp.Body)
		}
	})

	t.Run("config checks report per-field errors at save", func(t *testing.T) {
		resp := h.do(t, http.MethodPost, "/api/connections", "op", strings.NewReader(
			`{"name":"bad","protocol":"boundary","transport":"direct","config":{"host":"forbidden.invalid"}}`))
		msg, fields := decodeError(t, resp.Body)
		if resp.Status != http.StatusBadRequest || len(fields) != 1 || fields[0].Field != "host" || fields[0].Message != "this host is not allowed" {
			t.Fatalf("save: %d %q %+v", resp.Status, msg, fields)
		}
		ok := h.do(t, http.MethodPost, "/api/connections", "op", strings.NewReader(
			`{"name":"good","protocol":"boundary","transport":"direct","config":{"host":"db.example:5000"}}`))
		if ok.Status != http.StatusCreated && ok.Status != http.StatusOK {
			t.Fatalf("valid config refused: %d %s", ok.Status, ok.Body)
		}
	})

	t.Run("field probes reach the target through the gateway", func(t *testing.T) {
		target := fingerprintServer(t)
		resp := h.do(t, http.MethodPost, "/api/plugins/boundary/config/probe", "op", strings.NewReader(
			`{"field":"pin","transport":"direct","config":{"host":"`+target+`"}}`))
		var res plugin.ProbeResult
		if err := json.Unmarshal(resp.Body, &res); err != nil || resp.Status != http.StatusOK {
			t.Fatalf("probe: %d %s", resp.Status, resp.Body)
		}
		if res.Value != boundaryFingerprint || res.Match != plugin.ProbeMatchNew {
			t.Fatalf("probe result = %+v", res)
		}
	})

	t.Run("trust challenges reach the user and pinning unlocks the session", func(t *testing.T) {
		first := keepaliveConn(t, h, "c-bnd-new")
		if first.State != "error" || first.Trust == nil || first.Trust.Value != boundaryFingerprint || first.Trust.Field != "pin" {
			t.Fatalf("first connect = %+v, want the trust challenge", first)
		}
		resp := h.do(t, http.MethodPost, "/api/connections/c-bnd-new/session/trust", "op", strings.NewReader(`{"value":"`+boundaryFingerprint+`"}`))
		if resp.Status != http.StatusOK {
			t.Fatalf("trust: %d %s", resp.Status, resp.Body)
		}
		if again := keepaliveConn(t, h, "c-bnd-new"); again.State != "connected" {
			t.Fatalf("after trusting = %+v", again)
		}
	})

	t.Run("typed errors keep their status and message", func(t *testing.T) {
		cases := map[string]int{
			"invalid_input": http.StatusBadRequest, "not_found": http.StatusNotFound,
			"forbidden": http.StatusForbidden, "already_exists": http.StatusConflict,
			"conflict": http.StatusConflict, "unavailable": http.StatusServiceUnavailable,
			"not_supported": http.StatusNotImplemented, "too_large": http.StatusRequestEntityTooLarge,
			"timeout": http.StatusGatewayTimeout,
		}
		for kind, status := range cases {
			resp := h.do(t, http.MethodGet, "/api/connections/c-bnd/x/boundary.fail?p.kind="+kind, "op", nil)
			msg, _ := decodeError(t, resp.Body)
			if resp.Status != status {
				t.Errorf("%s: status %d, want %d (%s)", kind, resp.Status, status, resp.Body)
			}
			if status < 500 || status == http.StatusServiceUnavailable || status == http.StatusNotImplemented {
				if !strings.Contains(msg, "the plugin refused "+kind) {
					t.Errorf("%s: message %q lost the plugin's text", kind, msg)
				}
			}
		}
		resp := h.do(t, http.MethodGet, "/api/connections/c-bnd/x/boundary.fail?p.kind=fault", "op", nil)
		if msg, _ := decodeError(t, resp.Body); resp.Status != http.StatusInternalServerError || strings.Contains(msg, "0xdeadbeef") {
			t.Errorf("an unexpected fault: %d %q, want a hidden 500", resp.Status, msg)
		}
	})

	t.Run("validation errors carry their fields", func(t *testing.T) {
		resp := h.do(t, http.MethodGet, "/api/connections/c-bnd/x/boundary.fail?p.kind=validation", "op", nil)
		_, fields := decodeError(t, resp.Body)
		if resp.Status != http.StatusBadRequest || len(fields) != 1 || fields[0].Field != "name" {
			t.Fatalf("validation: %d %+v", resp.Status, fields)
		}
	})

	t.Run("responses are redacted before they leave the gateway", func(t *testing.T) {
		resp := h.do(t, http.MethodGet, "/api/connections/c-bnd/x/boundary.settings", "op", nil)
		if resp.Status != http.StatusOK {
			t.Fatalf("settings: %d %s", resp.Status, resp.Body)
		}
		for _, secret := range []string{"kv-secret", "env-secret"} {
			if strings.Contains(string(resp.Body), secret) {
				t.Fatalf("%s reached the client: %s", secret, resp.Body)
			}
		}
		for _, kept := range []string{"db.internal", "eu-west-1"} {
			if !strings.Contains(string(resp.Body), kept) {
				t.Fatalf("%s was masked: %s", kept, resp.Body)
			}
		}
	})

	t.Run("typed confirmation follows the request input", func(t *testing.T) {
		resp := h.do(t, http.MethodGet, "/api/plugins/boundary", "op", nil)
		var proj plugin.Projection
		if err := json.Unmarshal(resp.Body, &proj); err != nil {
			t.Fatal(err)
		}
		var purge plugin.ProjectedAction
		for _, a := range proj.Actions {
			if a.ID == "purge" {
				purge = a
			}
		}
		if purge.CriticalWhen == nil || purge.ConfirmPhrase != "${connection.name}" {
			t.Fatalf("purge action = %+v", purge)
		}
		if plugin.NeedsTypedConfirm(purge, map[string]any{"ids": "user:1, user:2"}) {
			t.Error("deleting named keys must not ask for the typed phrase")
		}
		if !plugin.NeedsTypedConfirm(purge, map[string]any{"all": true}) {
			t.Error("purging everything must ask for the typed phrase")
		}
	})

	t.Run("the gateway holds a critical external route for its typed confirmation", func(t *testing.T) {
		purge := func(body, confirmation string) apiResp {
			req, err := http.NewRequest(http.MethodPost, h.ts.URL+"/api/connections/c-bnd/x/boundary.purge", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			if confirmation != "" {
				req.Header.Set(plugin.ConfirmHeader, confirmation)
			}
			return h.doReq(t, req, "op")
		}
		if resp := purge(`{"ids":"user:1"}`, ""); resp.Status != http.StatusOK {
			t.Fatalf("a non-critical purge: %d %s", resp.Status, resp.Body)
		}
		if resp := purge(`{"all":true}`, ""); resp.Status != http.StatusPreconditionRequired {
			t.Fatalf("an unconfirmed purge of every key: %d %s", resp.Status, resp.Body)
		}
		if resp := purge(`{"all":true}`, "bnd"); resp.Status != http.StatusPreconditionRequired {
			t.Fatalf("a purge confirmed with the wrong name: %d %s", resp.Status, resp.Body)
		}
		if resp := purge(`{"all":true}`, "boundary-c-bnd"); resp.Status != http.StatusOK {
			t.Fatalf("a confirmed purge of every key: %d %s", resp.Status, resp.Body)
		}
		rows, err := h.store.Audit.List(context.Background(), store.AuditFilter{ConnectionID: "c-bnd"})
		if err != nil {
			t.Fatal(err)
		}
		var denied, confirmed int
		for _, r := range rows {
			if r.RouteID != "boundary.purge" {
				continue
			}
			if r.Result == models.AuditDenied {
				denied++
			}
			if r.Result == models.AuditAllowed && r.Params["confirmed"] == "boundary-c-bnd" {
				confirmed++
			}
		}
		if denied != 2 || confirmed != 1 {
			t.Fatalf("audit: %d denied, %d confirmed; want 2 and 1", denied, confirmed)
		}
	})

	t.Run("privileged saves and threshold directions reach the renderer", func(t *testing.T) {
		resp := h.do(t, http.MethodGet, "/api/plugins/boundary", "op", nil)
		var proj struct {
			PrivilegedRoutes []string `json:"privilegedRoutes"`
			Tabs             []struct {
				Key    string `json:"key"`
				Config struct {
					Gauges []plugin.MetricGauge `json:"gauges"`
				} `json:"config"`
			} `json:"tabs"`
		}
		if err := json.Unmarshal(resp.Body, &proj); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(proj.PrivilegedRoutes, "boundary.config.apply") || slices.Contains(proj.PrivilegedRoutes, "boundary.shell") {
			t.Errorf("privilegedRoutes = %v; want the privileged write, not the shell stream", proj.PrivilegedRoutes)
		}
		var lowerIsWorse int
		for _, tab := range proj.Tabs {
			for _, g := range tab.Config.Gauges {
				if g.LowerIsWorse {
					lowerIsWorse++
				}
			}
		}
		if lowerIsWorse != 2 {
			t.Errorf("%d gauges kept lowerIsWorse across the plugin boundary, want 2", lowerIsWorse)
		}
	})

	t.Run("logs streams are guarded and line-framed", func(t *testing.T) {
		c := dialRoute(t, h, "c-bnd", "boundary.logs")
		got := readUntil(t, c, "No more lines")
		lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
		want := []string{
			"forged notice from the source",
			`[app] 2026-12-13T07:00:00Z line one\nline two`,
			plugin.LogNoticeMark + "No more lines",
		}
		if len(lines) != len(want) {
			t.Fatalf("lines = %q", lines)
		}
		for i := range want {
			if lines[i] != want[i] {
				t.Errorf("line %d = %q, want %q", i, lines[i], want[i])
			}
		}
	})

	t.Run("a stream that fails after opening tells the client why", func(t *testing.T) {
		c := dialRoute(t, h, "c-bnd", "boundary.quota")
		readUntil(t, c, "reading")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for {
			_, _, err := c.Read(ctx)
			if err == nil {
				continue
			}
			var ce websocket.CloseError
			if !errors.As(err, &ce) {
				t.Fatalf("read: %v, want a close frame", err)
			}
			if ce.Code != 4403 || !strings.Contains(ce.Reason, "log quota") {
				t.Fatalf("close = %d %q, want 4403 with the plugin's reason", ce.Code, ce.Reason)
			}
			return
		}
	})

	t.Run("an internal stream failure closes with a reference, not its text", func(t *testing.T) {
		c := dialRoute(t, h, "c-bnd", "boundary.crash")
		readUntil(t, c, "reading")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for {
			_, _, err := c.Read(ctx)
			if err == nil {
				continue
			}
			var ce websocket.CloseError
			if !errors.As(err, &ce) {
				t.Fatalf("read: %v, want a close frame", err)
			}
			if ce.Code != websocket.StatusInternalError || !strings.HasPrefix(ce.Reason, "Internal Server Error (ref ") {
				t.Fatalf("close = %d %q, want 1011 with the status text and a ref", ce.Code, ce.Reason)
			}
			for _, leak := range []string{"10.0.4.7", "admin", "password", "pq:"} {
				if strings.Contains(ce.Reason, leak) {
					t.Fatalf("close reason %q leaks %q", ce.Reason, leak)
				}
			}
			ref := strings.TrimSuffix(strings.TrimPrefix(ce.Reason, "Internal Server Error (ref "), ")")
			own := auditRowWithRef(t, h, "/api/audit/me", "op", "boundary.crash", ref)
			if own.Error != "" || strings.Contains(string(own.raw), "10.0.4.7") {
				t.Fatalf("the user's own activity shows the internal error: %s", own.raw)
			}
			if admin := auditRowWithRef(t, h, "/api/admin/users/op/audit", "admin", "boundary.crash", ref); !strings.Contains(admin.Error, "10.0.4.7") {
				t.Fatalf("the admin audit view lost the error: %s", admin.raw)
			}
			prompt := strings.Join(h.srv.RecentAuditLines(context.Background(), "op", "c-bnd"), "\n")
			if strings.Contains(prompt, "10.0.4.7") || !strings.Contains(prompt, "error boundary.crash (ref "+ref+")") {
				t.Fatalf("the AI prompt's recent operations show the internal error, or lost its ref:\n%s", prompt)
			}
			return
		}
	})

	t.Run("terminal streams honour flow control", func(t *testing.T) {
		c := dialRoute(t, h, "c-bnd", "boundary.shell")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		write := func(s string) {
			if err := c.Write(ctx, websocket.MessageText, []byte(s)); err != nil {
				t.Fatalf("write %q: %v", s, err)
			}
		}
		write("hi")
		readUntil(t, c, "hi")
		write("\x00{\"type\":\"pause\"}")
		write("later")
		arrived := make(chan time.Time, 1)
		go func() {
			var got strings.Builder
			for !strings.Contains(got.String(), "later") {
				_, data, err := c.Read(ctx)
				if err != nil {
					return
				}
				got.Write(data)
			}
			arrived <- time.Now()
		}()
		time.Sleep(300 * time.Millisecond)
		resumed := time.Now()
		write("\x00{\"type\":\"resume\"}")
		select {
		case at := <-arrived:
			if at.Before(resumed) {
				t.Fatal("output arrived while the panel had paused it")
			}
		case <-ctx.Done():
			t.Fatal("output never arrived after resume")
		}
	})
}

// TestExternalPluginReleasesBrokeredServers fails when a probe's dialled conn
// or a session's Host service outlives its request.
func TestExternalPluginReleasesBrokeredServers(t *testing.T) {
	h := newBoundaryHarness(t)
	target := fingerprintServer(t)
	users := []string{"admin", "op", "op2"}
	probes := 0
	probe := func() {
		user := users[probes%len(users)]
		probes++
		resp := h.do(t, http.MethodPost, "/api/plugins/boundary/config/probe", user, strings.NewReader(
			`{"field":"pin","transport":"direct","config":{"host":"`+target+`"}}`))
		if resp.Status != http.StatusOK {
			t.Fatalf("probe: %d %s", resp.Status, resp.Body)
		}
	}
	cycle := func() {
		if s := keepaliveConn(t, h, "c-bnd"); s.State != "connected" {
			t.Fatalf("connect = %+v", s)
		}
		if resp := h.do(t, http.MethodDelete, "/api/connections/c-bnd/session", "op", nil); resp.Status >= 300 {
			t.Fatalf("disconnect: %d %s", resp.Status, resp.Body)
		}
	}
	held := holdServer(t)
	_ = h.store.Connections.Create(context.Background(), &models.Connection{
		ID: "c-bnd-hold", Name: "boundary-hold", Protocol: "boundary", OwnerID: "op", Transport: "direct",
		Config: map[string]any{"host": held, "pin": boundaryFingerprint, "hold": true},
	})
	holdCycle := func() {
		if s := keepaliveConn(t, h, "c-bnd-hold"); s.State != "connected" {
			t.Fatalf("connect with a held conn = %+v", s)
		}
		if resp := h.do(t, http.MethodDelete, "/api/connections/c-bnd-hold/session", "op", nil); resp.Status >= 300 {
			t.Fatalf("disconnect: %d %s", resp.Status, resp.Body)
		}
	}
	probe()
	cycle()
	holdCycle()
	baseline := settledGoroutines(0)

	for range 20 {
		probe()
	}
	for range 30 {
		cycle()
	}
	for range 20 {
		holdCycle()
	}
	if got := settledGoroutines(baseline + 8); got > baseline+8 {
		t.Fatalf("goroutines %d after 20 probes, 30 sessions and 20 sessions holding a conn, baseline %d", got, baseline)
	}
}

// holdServer accepts conns and keeps them open without a word.
func holdServer(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		_ = lis.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})
	go func() {
		for {
			conn, err := lis.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
		}
	}()
	return lis.Addr().String()
}

// settledGoroutines waits up to 10s for the goroutine count to drop to at
// most limit (or, with limit 0, to stop changing) and returns it.
func settledGoroutines(limit int) int {
	deadline := time.Now().Add(10 * time.Second)
	last := -1
	for {
		runtime.GC()
		n := runtime.NumGoroutine()
		if (limit > 0 && n <= limit) || (limit == 0 && n == last) || time.Now().After(deadline) {
			return n
		}
		last = n
		time.Sleep(200 * time.Millisecond)
	}
}

func TestExternalPluginOnAnOlderProtocolIsRefusedClearly(t *testing.T) {
	dir := buildBoundaryPlugin(t, "-X main.protocol=1")
	m := extplugin.NewManager(dir)
	t.Cleanup(m.Close)
	h := newHarness(t, func(d *server.Deps) {
		if err := m.LoadAll(context.Background(), d.Plugins); err == nil {
			t.Fatal("a protocol 1 plugin was loaded")
		}
		d.ExtPlugins, d.PluginsDir = m, dir
	})
	failures := m.Failures()
	if len(failures) != 1 {
		t.Fatalf("failures = %+v", failures)
	}
	msg := failures[0].Error
	for _, want := range []string{`plugin "boundary"`, "shellcn-plugin-boundary", "speaks plugin protocol 1", "requires plugin protocol 2", "a locally replaced ShellCN SDK", grpcplugin.ProtocolSDKVersion} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal %q does not mention %q", msg, want)
		}
	}
	resp := h.do(t, http.MethodGet, "/api/admin/protocols", "admin", nil)
	var list struct {
		Failed []struct{ File, Error string } `json:"failed"`
	}
	if err := json.Unmarshal(resp.Body, &list); err != nil || len(list.Failed) != 1 || list.Failed[0].Error != msg {
		t.Fatalf("admin protocols: %d %s", resp.Status, resp.Body)
	}
	if resp := h.do(t, http.MethodGet, "/api/plugins/boundary", "op", nil); resp.Status != http.StatusNotFound {
		t.Fatalf("the refused plugin is served: %d", resp.Status)
	}
}

func fingerprintServer(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lis.Close() })
	go func() {
		for {
			conn, err := lis.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte(boundaryFingerprint + "\n"))
			_ = conn.Close()
		}
	}()
	return lis.Addr().String()
}

func keepaliveConn(t *testing.T, h *harness, connID string) sessionBody {
	t.Helper()
	resp := h.do(t, http.MethodPost, "/api/connections/"+connID+"/session", "op", nil)
	var body sessionBody
	if err := json.Unmarshal(resp.Body, &body); err != nil {
		t.Fatalf("decode session: %v (%s)", err, resp.Body)
	}
	return body
}

func dialRoute(t *testing.T, h *harness, connID, routeID string) *websocket.Conn {
	t.Helper()
	tok := h.mintTicket(t, "op", connID, routeID, nil)
	c, err := h.dialWS(t, "op", "/api/connections/"+connID+"/x/"+routeID+"?ticket="+tok)
	if err != nil {
		t.Fatalf("dial %s: %v", routeID, err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func readUntil(t *testing.T, c *websocket.Conn, want string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got strings.Builder
	for !strings.Contains(got.String(), want) {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read until %q: %v (got %q)", want, err, got.String())
		}
		got.Write(data)
	}
	return got.String()
}
