package sshsftp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const testProxyPrefix = "/api/connections/c1/proxy"

func tunnelSession(t *testing.T, srv *sshTestServer, storage plugin.Storage) *Session {
	t.Helper()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}, Storage: storage})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess.(*Session)
}

func tunnelRC(s *Session, storage plugin.Storage, params map[string]string, body any) *plugin.RequestContext {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	return plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, s, params, url.Values{}, raw).
		WithStorage(storage).WithProxyPrefix(testProxyPrefix)
}

func proxyGet(s *Session, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set(plugin.ProxyPrefixHeader, testProxyPrefix)
	req.Header.Set("Accept", "text/html,*/*")
	rec := httptest.NewRecorder()
	s.ServeHTTPProxy(rec, req)
	return rec
}

// webOnlyReachableFromServer serves a page on loopback, the way a service
// bound to the SSH server's localhost would be.
func webOnlyReachableFromServer(t *testing.T) (port int, seen chan string) {
	t.Helper()
	seen = make(chan string, 8)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.URL.Path
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "dashboard")
	}))
	t.Cleanup(web.Close)
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(web.URL, "http://"))
	n, _ := strconv.Atoi(p)
	return n, seen
}

func TestWebTunnelOpensAServiceOnlyTheServerReaches(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	storage := newTestPluginStorage()
	s := tunnelSession(t, srv, storage)
	port, seen := webOnlyReachableFromServer(t)

	created, err := tunnelCreate(tunnelRC(s, storage, nil, map[string]any{"name": "Grafana", "host": "127.0.0.1", "port": port, "scheme": "http"}))
	if err != nil {
		t.Fatal(err)
	}
	tun := created.(webTunnel)

	page, err := tunnelList(tunnelRC(s, storage, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	rows := page.(plugin.Page[plugin.TableRow]).Items
	if len(rows) != 1 || rows[0]["target"] != tun.target() || rows[0]["name"] != "Grafana" {
		t.Fatalf("tunnel list = %+v", rows)
	}

	opened, err := tunnelOpen(tunnelRC(s, storage, map[string]string{"id": tun.ID}, nil))
	if err != nil {
		t.Fatal(err)
	}
	link := opened.(map[string]any)["url"].(string)
	if want := testProxyPrefix + "/tunnel/" + tun.ID + "/"; link != want {
		t.Fatalf("open url = %q, want %q", link, want)
	}

	rec := proxyGet(s, "/tunnel/"+tun.ID+"/api/health")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "dashboard") {
		t.Fatalf("proxied tunnel = %d %q", rec.Code, rec.Body.String())
	}
	if path := <-seen; path != "/api/health" {
		t.Fatalf("upstream path = %q, want /api/health", path)
	}
}

func TestWebTunnelReachesOnlySavedTunnels(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	storage := newTestPluginStorage()
	s := tunnelSession(t, srv, storage)
	if rec := proxyGet(s, "/tunnel/not-a-tunnel/"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown tunnel = %d, want 404", rec.Code)
	}
	for _, path := range []string{"/", "/container/x/80/", "/tunnel/"} {
		if rec := proxyGet(s, path); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d, want 400", path, rec.Code)
		}
	}
}

func TestWebTunnelExplainsAServerThatRefusesForwarding(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	storage := newTestPluginStorage()
	s := tunnelSession(t, srv, storage)
	port, _ := webOnlyReachableFromServer(t)
	created, err := tunnelCreate(tunnelRC(s, storage, nil, map[string]any{"name": "app", "port": port}))
	if err != nil {
		t.Fatal(err)
	}
	srv.noForwarding.Store(true)
	rec := proxyGet(s, "/tunnel/"+created.(webTunnel).ID+"/")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("refused forwarding = %d %q, want 502", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, "could not open") || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("refused forwarding page = %q, want a readable reason", body)
	}
}

func TestWebTunnelInputIsValidated(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	storage := newTestPluginStorage()
	s := tunnelSession(t, srv, storage)
	for _, body := range []map[string]any{
		{"name": "x", "port": 0},
		{"name": "x", "port": 70000},
		{"name": "x", "port": 80, "scheme": "ftp"},
		{"name": "x", "port": 80, "host": "evil.example/@x"},
		{"name": "x", "port": 80, "host": "localhost:22"},
		{"name": "x", "port": 80, "host": "db\tinternal"},
		{"name": "x", "port": 80, "host": "dé.example"},
		{"name": "x", "port": 80, "host": "-bad.example"},
		{"name": "  ", "port": 80},
	} {
		if _, err := tunnelCreate(tunnelRC(s, storage, nil, body)); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("%v: err = %v, want invalid input", body, err)
		}
	}
	created, err := tunnelCreate(tunnelRC(s, storage, nil, map[string]any{"name": "app", "port": 8080}))
	if err != nil {
		t.Fatal(err)
	}
	if tun := created.(webTunnel); tun.Host != "localhost" || tun.Scheme != "http" {
		t.Fatalf("defaults = %+v, want localhost over http", tun)
	}
	for _, host := range []string{"10.0.0.5", "::1", "grafana.internal", "my_service"} {
		if _, err := tunnelCreate(tunnelRC(s, storage, nil, map[string]any{"name": "ok", "port": 80, "host": host})); err != nil {
			t.Fatalf("host %q: %v", host, err)
		}
	}
}

func TestWebTunnelAuditNamesWhatItReaches(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	storage := newTestPluginStorage()
	s := tunnelSession(t, srv, storage)
	create := tunnelRC(s, storage, nil, map[string]any{"name": "Metadata", "host": "169.254.169.254", "port": 80})
	created, err := tunnelCreate(create)
	if err != nil {
		t.Fatal(err)
	}
	id := created.(webTunnel).ID
	open := tunnelRC(s, storage, map[string]string{"id": id}, nil)
	if _, err := tunnelOpen(open); err != nil {
		t.Fatal(err)
	}
	del := tunnelRC(s, storage, map[string]string{"id": id}, nil)
	if _, err := tunnelDelete(del); err != nil {
		t.Fatal(err)
	}
	for name, rc := range map[string]*plugin.RequestContext{"create": create, "open": open, "delete": del} {
		d := rc.AuditDetails()
		if d["tunnel"] != id || d["name"] != "Metadata" || d["target"] != "http://169.254.169.254:80" {
			t.Fatalf("%s audit detail = %v", name, d)
		}
	}
}

func TestWebTunnelRoutesCarryRisk(t *testing.T) {
	want := map[string]plugin.RiskLevel{
		"ssh.tunnel.list":   plugin.RiskSafe,
		"ssh.tunnel.create": plugin.RiskWrite,
		"ssh.tunnel.open":   plugin.RiskPrivileged,
		"ssh.tunnel.delete": plugin.RiskDestructive,
	}
	for _, route := range TunnelRoutes("ssh", "ssh") {
		if route.Risk != want[route.ID] || route.Permission == "" || route.AuditEvent == "" {
			t.Fatalf("%s: risk %q permission %q audit %q", route.ID, route.Risk, route.Permission, route.AuditEvent)
		}
		delete(want, route.ID)
	}
	if len(want) != 0 {
		t.Fatalf("missing routes: %v", want)
	}
}

func TestTunnelsTabOffersOpenOnEveryRow(t *testing.T) {
	cfg := TunnelsTab("ssh").Config.(plugin.TableConfig)
	if len(cfg.InlineActionIDs) != 1 || cfg.InlineActionIDs[0] != "ssh.tunnel.open" {
		t.Fatalf("inline actions = %v, want the open action", cfg.InlineActionIDs)
	}
	for _, col := range cfg.Columns {
		if col.Key == "createdAt" && col.Type != plugin.ColumnRelativeTime {
			t.Fatalf("createdAt type = %q, want relative time", col.Type)
		}
	}
}
