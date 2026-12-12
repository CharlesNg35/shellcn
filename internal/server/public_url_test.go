package server_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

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
