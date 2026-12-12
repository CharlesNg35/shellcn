package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
)

func TestLoginRefusesRequestsFromOtherOrigins(t *testing.T) {
	h := newHarness(t)
	hash, _ := auth.HashPassword("s3cret-pw")
	if err := h.store.Users.Create(context.Background(), &models.User{ID: "atk", Username: "attacker", Roles: []models.Role{models.RoleViewer}}, hash); err != nil {
		t.Fatal(err)
	}
	body := `{"username":"attacker","password":"s3cret-pw"}`
	login := func(headers map[string]string) apiResp {
		req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/auth/login", strings.NewReader(body))
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		return h.doReq(t, req, "")
	}
	proxyOrigin := strings.Replace(h.ts.URL, "127.0.0.1", "localhost", 1)

	for name, headers := range map[string]map[string]string{
		"same-site proxied page":    {"Content-Type": "application/json", "Sec-Fetch-Site": "same-site", "Origin": proxyOrigin},
		"origin only":               {"Content-Type": "application/json", "Origin": proxyOrigin},
		"no-cors text/plain":        {"Content-Type": "text/plain", "Sec-Fetch-Site": "same-site", "Origin": proxyOrigin},
		"text/plain without origin": {"Content-Type": "text/plain"},
		"form post":                 {"Content-Type": "application/x-www-form-urlencoded"},
	} {
		t.Run(name, func(t *testing.T) {
			r := login(headers)
			if r.Status != http.StatusForbidden && r.Status != http.StatusUnsupportedMediaType {
				t.Fatalf("status %d, want 403 or 415", r.Status)
			}
			if len(r.Header.Values("Set-Cookie")) != 0 {
				t.Fatalf("refused login still set cookies: %q", r.Header.Values("Set-Cookie"))
			}
		})
	}

	for name, headers := range map[string]map[string]string{
		"app page":       {"Content-Type": "application/json", "Sec-Fetch-Site": "same-origin", "Origin": h.ts.URL},
		"non-browser":    {"Content-Type": "application/json"},
		"typed into bar": {"Content-Type": "application/json", "Sec-Fetch-Site": "none"},
	} {
		t.Run(name, func(t *testing.T) {
			if r := login(headers); r.Status != http.StatusOK {
				t.Fatalf("status %d (%s), want 200", r.Status, r.Body)
			}
		})
	}
}

func TestAuthenticatedWritesRefuseOtherOrigins(t *testing.T) {
	h := newHarness(t)
	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/auth/logout", nil)
	req.Header.Set("Sec-Fetch-Site", "same-site")
	if r := h.doReq(t, req, "admin"); r.Status != http.StatusForbidden {
		t.Fatalf("cross-origin logout: %d, want 403", r.Status)
	}
	req, _ = http.NewRequest(http.MethodGet, h.ts.URL+"/api/auth/me", nil)
	req.Header.Set("Sec-Fetch-Site", "same-site")
	if r := h.doReq(t, req, "admin"); r.Status != http.StatusOK {
		t.Fatalf("cross-origin read: %d, want 200", r.Status)
	}
}
