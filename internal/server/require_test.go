package server_test

import (
	"net/http"
	"strings"
	"testing"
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
