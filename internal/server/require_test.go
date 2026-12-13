package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A handler's extra permission check applies the connection's real policy:
// a grant that allows the route but not the step it escalates to is refused.
func TestHandlerRequireAppliesConnectionPolicy(t *testing.T) {
	h := newHarness(t)
	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/x/tester.escalate", "op", nil); resp.Status != http.StatusOK {
		t.Fatalf("owner: want 200, got %d (%s)", resp.Status, resp.Body)
	}
	resp := h.do(t, http.MethodPost, "/api/connections/c-op/grants", "op",
		strings.NewReader(`{"subjectId":"viewer","access":"view"}`))
	if resp.Status != http.StatusCreated {
		t.Fatalf("grant view: want 201, got %d (%s)", resp.Status, resp.Body)
	}
	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/x/tester.list", "viewer", nil); resp.Status != http.StatusOK {
		t.Fatalf("view grant should allow a safe route: got %d", resp.Status)
	}
	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/x/tester.escalate", "viewer", nil); resp.Status != http.StatusForbidden {
		t.Fatalf("view grant must not pass a destructive Require: got %d (%s)", resp.Status, resp.Body)
	}
}

// A handler cannot weaken the check it escalates to: Require runs at no less
// than the route's own risk.
func TestHandlerRequireIsNeverBelowTheRouteRisk(t *testing.T) {
	const role models.Role = "narrow"
	h := newHarness(t, func(d *server.Deps) {
		for _, p := range []struct {
			perm string
			risk plugin.RiskLevel
		}{{"tester.write", plugin.RiskDestructive}, {"tester.read", plugin.RiskSafe}} {
			if err := d.Policy.AddRolePermissionPolicy(role, p.perm, p.risk); err != nil {
				t.Fatal(err)
			}
		}
	})
	ctx := context.Background()
	if err := h.store.Users.Create(ctx, &models.User{ID: "narrow", Username: "narrow", Roles: []models.Role{role}}, ""); err != nil {
		t.Fatal(err)
	}
	h.sessions["narrow"] = h.sessionMgr.Create("narrow")
	if err := h.store.Connections.Create(ctx, &models.Connection{ID: "c-narrow", Name: "n", Protocol: "tester", OwnerID: "narrow", Transport: "direct"}); err != nil {
		t.Fatal(err)
	}
	if resp := h.do(t, http.MethodGet, "/api/connections/c-narrow/x/tester.list", "narrow", nil); resp.Status != http.StatusOK {
		t.Fatalf("the role allows a safe read: got %d (%s)", resp.Status, resp.Body)
	}
	resp := h.do(t, http.MethodPost, "/api/connections/c-narrow/x/tester.weak_require", "narrow", strings.NewReader(`{}`))
	if resp.Status != http.StatusForbidden {
		t.Fatalf("a Require below the route's destructive risk must be checked as destructive: got %d (%s)", resp.Status, resp.Body)
	}
}
