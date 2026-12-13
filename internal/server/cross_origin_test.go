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

func TestPrivilegedGetRoutesRefuseOtherOrigins(t *testing.T) {
	h := newHarness(t)
	for site, want := range map[string]int{
		"":            http.StatusOK,
		"same-origin": http.StatusOK,
		"none":        http.StatusOK,
		"same-site":   http.StatusForbidden,
		"cross-site":  http.StatusForbidden,
	} {
		req, _ := http.NewRequest(http.MethodGet, h.ts.URL+"/api/connections/c-op/x/tester.secret.reveal", nil)
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		if r := h.doReq(t, req, "op"); r.Status != want {
			t.Errorf("Sec-Fetch-Site %q: %d (%s), want %d", site, r.Status, r.Body, want)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, h.ts.URL+"/api/connections/c-op/x/tester.list", nil)
	req.Header.Set("Sec-Fetch-Site", "same-site")
	if r := h.doReq(t, req, "op"); r.Status != http.StatusOK {
		t.Fatalf("a safe GET from another origin: %d, want 200", r.Status)
	}
}

func TestProxyOriginRefusesWritesFromOtherOrigins(t *testing.T) {
	h := newHarness(t)
	resp, client := h.openProxy(t, "op", "c-op", "/services/default/app/80/")
	if resp.Status != http.StatusOK {
		t.Fatalf("open proxy: %d %s", resp.Status, resp.Body)
	}
	target := h.proxy.URL + "/api/connections/c-op/proxy/services/default/app/80/api/items"
	for site, want := range map[string]int{
		"same-origin": http.StatusOK,
		"same-site":   http.StatusForbidden,
		"cross-site":  http.StatusForbidden,
	} {
		req, _ := http.NewRequest(http.MethodPost, target, nil)
		req.Header.Set("Sec-Fetch-Site", site)
		if r := send(t, client, req); r.Status != want {
			t.Errorf("POST with Sec-Fetch-Site %q: %d, want %d", site, r.Status, want)
		}
	}
}
