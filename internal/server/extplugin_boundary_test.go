package server_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/extplugin"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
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
		if purge.CriticalWhen == nil || purge.ConfirmPhrase != "${input.selector}" {
			t.Fatalf("purge action = %+v", purge)
		}
		if plugin.NeedsTypedConfirm(purge, map[string]any{"selector": "app=web"}) {
			t.Error("a scoped purge must not ask for the typed phrase")
		}
		if !plugin.NeedsTypedConfirm(purge, map[string]any{"all": true}) {
			t.Error("purging everything must ask for the typed phrase")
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
	for _, want := range []string{`plugin "boundary"`, "shellcn-plugin-boundary", "plugin protocol 1", "requires plugin protocol 2", grpcplugin.ProtocolSDKVersion} {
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
