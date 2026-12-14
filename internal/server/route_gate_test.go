package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
)

var gatedCalls atomic.Int64

var dropCalls atomic.Int64

func TestBlockedRouteIsRefusedBeforeTheHandler(t *testing.T) {
	h := newHarness(t)
	before := gatedCalls.Load()

	resp := h.do(t, http.MethodPost, "/api/connections/c-op/x/tester.gated", "op", strings.NewReader(`{}`))
	if resp.Status != http.StatusForbidden {
		t.Fatalf("blocked route status = %d, want 403", resp.Status)
	}
	if !strings.Contains(string(resp.Body), "read-only") {
		t.Fatalf("the refusal must carry the reason: %s", resp.Body)
	}
	if gatedCalls.Load() != before {
		t.Fatal("the handler of a blocked route ran")
	}
	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/x/tester.list", "op", nil); resp.Status != http.StatusOK {
		t.Fatalf("an unblocked route on the same session = %d", resp.Status)
	}
	var denied bool
	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID == "tester.gated" && r.Result != models.AuditAllowed {
			denied = true
		}
	}
	if !denied {
		t.Fatal("the refused call left no audit row")
	}
}

func TestSessionStatusListsBlockedRoutes(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections/c-op/session", "op", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("keepalive = %d: %s", resp.Status, resp.Body)
	}
	var dto struct {
		State         string            `json:"state"`
		BlockedRoutes map[string]string `json:"blockedRoutes"`
	}
	if err := json.Unmarshal(resp.Body, &dto); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if dto.State != "connected" || dto.BlockedRoutes["tester.gated"] == "" {
		t.Fatalf("session status = %+v, want the blocked route and its reason", dto)
	}
}
