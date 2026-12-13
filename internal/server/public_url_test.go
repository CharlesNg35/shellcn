package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
)

// Behind a proxy whose address is not trusted, the configured public URL still
// makes cookies secure and links https.
func TestPublicURLDecidesCookieSecurityAndLinks(t *testing.T) {
	public := &url.URL{Scheme: "https", Host: "shellcn.example.com"}
	h := newHarness(t, func(d *server.Deps) { d.PublicURL = public })
	hash, _ := auth.HashPassword("s3cret-pw")
	if err := h.store.Users.Create(context.Background(), &models.User{ID: "pub", Username: "pubuser", Roles: []models.Role{models.RoleViewer}}, hash); err != nil {
		t.Fatal(err)
	}

	login := h.do(t, http.MethodPost, "/api/auth/login", "", strings.NewReader(`{"username":"pubuser","password":"s3cret-pw"}`))
	if login.Status != http.StatusOK {
		t.Fatalf("login: %d %s", login.Status, login.Body)
	}
	cookie := strings.Join(login.Header.Values("Set-Cookie"), "\n")
	if !strings.Contains(cookie, auth.SessionCookieNameFor(true)+"=") || !strings.Contains(cookie, "Secure") {
		t.Fatalf("session cookie is not the secure __Host- cookie: %s", cookie)
	}

	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/connections/c-op/agent/enrollments", nil)
	req.Host = "10.0.0.5:8081"
	req.Header.Set("X-Forwarded-Proto", "https")
	resp := h.doReq(t, req, "op")
	if resp.Status != http.StatusCreated {
		t.Fatalf("create enrollment: %d %s", resp.Status, resp.Body)
	}
	if !strings.Contains(string(resp.Body), "wss://shellcn.example.com/api/agent/connect") {
		t.Fatalf("enrollment does not use the public URL: %s", resp.Body)
	}
}

// A reverse proxy that rewrites Host leaves Origin as the public URL; that
// origin is still the app's own for writes and WebSockets.
func TestPublicURLOriginIsTrustedWhenTheProxyRewritesHost(t *testing.T) {
	const origin = "https://shellcn.example.com"
	post := func(h *harness) int {
		req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/auth/login", strings.NewReader(`{"username":"nobody","password":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		return h.doReq(t, req, "").Status
	}
	dial := func(h *harness, secure bool) error {
		mint, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/connections/c-op/tickets", strings.NewReader(`{"routeId":"tester.ws","params":{}}`))
		mint.Header.Set("Content-Type", "application/json")
		if secure {
			mint.Header.Set("X-Forwarded-Proto", "https")
		}
		minted := h.doReq(t, mint, "op")
		var ticket struct {
			Ticket string `json:"ticket"`
		}
		if err := json.Unmarshal(minted.Body, &ticket); err != nil || ticket.Ticket == "" {
			t.Fatalf("mint ticket: %d %s", minted.Status, minted.Body)
		}
		tok := ticket.Ticket
		hdr := http.Header{}
		hdr.Set("Cookie", auth.SessionCookieNameFor(secure)+"="+h.sessions["op"].ID)
		hdr.Set("Origin", origin)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, resp, err := websocket.Dial(ctx, h.wsURL("/api/connections/c-op/x/tester.ws?ticket="+tok), &websocket.DialOptions{HTTPHeader: hdr})
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if err == nil {
			_ = c.CloseNow()
		}
		return err
	}

	plain := newHarness(t)
	if got := post(plain); got != http.StatusForbidden {
		t.Fatalf("without a public URL a foreign origin got %d, want 403", got)
	}
	if dial(plain, false) == nil {
		t.Fatal("without a public URL a foreign origin opened a WebSocket")
	}

	public := newHarness(t, func(d *server.Deps) { d.PublicURL = &url.URL{Scheme: "https", Host: "shellcn.example.com"} })
	if got := post(public); got == http.StatusForbidden {
		t.Fatal("the public URL's origin was refused")
	}
	if err := dial(public, true); err != nil {
		t.Fatalf("the public URL's origin could not open a WebSocket: %v", err)
	}
}

// Browsers send Origin without a default port and with a lower-case host, so a
// public URL written as https://Host:443 must still trust it.
func TestPublicURLWithDefaultPortTrustsBrowserOrigin(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.PublicURL = &url.URL{Scheme: "https", Host: "ShellCN.example.com:443"} })
	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/auth/login", strings.NewReader(`{"username":"nobody","password":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://shellcn.example.com")
	if got := h.doReq(t, req, "").Status; got == http.StatusForbidden {
		t.Fatal("the public URL's origin was refused because of its explicit default port")
	}
}
