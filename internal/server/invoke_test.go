package server_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/ai/engine"
	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/policy"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func (h *harness) user(t *testing.T, id string) models.User {
	t.Helper()
	u, err := h.store.Users.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("get user %q: %v", id, err)
	}
	return u
}

func auditRows(t *testing.T, h *harness, connID string) []models.AuditEntry {
	t.Helper()
	rows, err := h.store.Audit.List(context.Background(), store.AuditFilter{ConnectionID: connID})
	if err != nil {
		t.Fatalf("audit list: %v", err)
	}
	return rows
}

// InvokeRoute is the shared secure pipeline the AI agent uses. These tests pin
// parity with HTTP dispatch: authz allow/deny, schema validation, handler error,
// audit recording, and the ai source marker.

func TestInvokeRouteAllowedRecordsAudit(t *testing.T) {
	h := newHarness(t)
	ctx := audit.WithSource(context.Background(), audit.SourceAI, "turn-7")

	result, err := h.srv.InvokeRoute(ctx, h.user(t, "op"), "c-op", "tester.list", nil, nil, "")
	if err != nil {
		t.Fatalf("invoke tester.list: %v", err)
	}
	page, ok := result.(plugin.Page[string])
	if !ok || len(page.Items) != 2 {
		t.Fatalf("unexpected result %#v", result)
	}

	var found bool
	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID == "tester.list" && r.Result == models.AuditAllowed {
			found = true
			if r.Source != audit.SourceAI || r.TurnID != "turn-7" {
				t.Fatalf("audit source/turn = %q/%q, want ai/turn-7", r.Source, r.TurnID)
			}
		}
	}
	if !found {
		t.Fatal("missing allowed audit row for tester.list")
	}
}

func TestInvokeRouteRedactsDeclaredKeys(t *testing.T) {
	h := newHarness(t)
	result, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.secret", nil, nil, "")
	if err != nil {
		t.Fatalf("invoke tester.secret: %v", err)
	}
	doc, ok := result.(map[string]any)
	if !ok || doc["token"] != plugin.RedactedValue || doc["name"] != "api" {
		t.Fatalf("result = %#v, want token redacted", result)
	}
}

func TestInvokeRouteDeniedForStranger(t *testing.T) {
	h := newHarness(t)
	// viewer is neither owner nor grantee of c-op → forbidden, audited denied.
	_, err := h.srv.InvokeRoute(context.Background(), h.user(t, "viewer"), "c-op", "tester.list", nil, nil, "")
	if !errors.Is(err, policy.ErrForbidden) {
		t.Fatalf("stranger invoke: want ErrForbidden, got %v", err)
	}
	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID == "tester.list" && r.Result == models.AuditDenied {
			return
		}
	}
	t.Fatal("missing denied audit row")
}

func TestInvokeRouteRBACBlocksRiskBeyondRole(t *testing.T) {
	h := newHarness(t)
	// viewer owns c-view but the viewer role cannot perform a destructive route,
	// exactly as over HTTP — the agent cannot exceed the user's RBAC.
	_, err := h.srv.InvokeRoute(context.Background(), h.user(t, "viewer"), "c-view", "tester.danger", nil, nil, "")
	if !errors.Is(err, policy.ErrForbidden) {
		t.Fatalf("viewer destructive: want ErrForbidden, got %v", err)
	}
}

func TestInvokeRouteValidationFailureSkipsHandler(t *testing.T) {
	h := newHarness(t)
	schemaOnlyCalls.Store(0)

	_, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.schema", nil, []byte(`{}`), "")
	if err == nil {
		t.Fatal("invalid input: want error")
	}
	if got := schemaOnlyCalls.Load(); got != 0 {
		t.Fatalf("handler ran despite invalid input: calls=%d", got)
	}

	if _, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.schema", nil, []byte(`{"name":"release"}`), ""); err != nil {
		t.Fatalf("valid input: %v", err)
	}
	if got := schemaOnlyCalls.Load(); got != 1 {
		t.Fatalf("handler call count = %d, want 1", got)
	}
}

func TestInvokeRouteHandlerErrorAudited(t *testing.T) {
	h := newHarness(t)
	_, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.unauth", nil, nil, "")
	if !errors.Is(err, plugin.ErrUnauthorized) {
		t.Fatalf("handler error: want ErrUnauthorized, got %v", err)
	}
	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID == "tester.unauth" && r.Result == models.AuditError {
			return
		}
	}
	t.Fatal("missing error audit row for tester.unauth")
}

func TestInvokeRouteResolvesPathParams(t *testing.T) {
	h := newHarness(t)
	result, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.echoparam", map[string]string{"name": "resolved"}, nil, "")
	if err != nil {
		t.Fatalf("invoke echoparam: %v", err)
	}
	if m, ok := result.(map[string]string); !ok || m["name"] != "resolved" {
		t.Fatalf("unexpected result %#v", result)
	}

	if _, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.echoparam", nil, nil, ""); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("missing required param: want ErrInvalidInput, got %v", err)
	}
}

func TestInvokeRouteRedactsSecretAuditParams(t *testing.T) {
	h := newHarness(t)
	_, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.redact", map[string]string{
		"name":     "visible",
		"password": "correct-horse",
	}, nil, "")
	if err != nil {
		t.Fatalf("invoke tester.redact: %v", err)
	}
	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID == "tester.redact" && r.Result == models.AuditAllowed {
			if got := r.Params["password"]; got != "***" {
				t.Fatalf("password audit param = %q, want redacted placeholder", got)
			}
			if got := r.Params["name"]; got != "visible" {
				t.Fatalf("name audit param = %q, want visible", got)
			}
			return
		}
	}
	t.Fatal("missing allowed audit row for tester.redact")
}

func TestInvokeRouteRejectsStreamRoutes(t *testing.T) {
	h := newHarness(t)
	if _, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.ws", nil, nil, ""); !errors.Is(err, plugin.ErrNotSupported) {
		t.Fatalf("stream route: want ErrNotSupported, got %v", err)
	}
}

func TestInvokeStreamSamplesSafeObservableStream(t *testing.T) {
	h := newHarness(t)
	ctx := audit.WithSource(context.Background(), audit.SourceAI, "turn-stream")

	result, err := h.srv.InvokeStream(ctx, h.user(t, "op"), "c-op", "tester.logs", map[string]string{"tail": "2"}, engine.StreamSampleOptions{
		Duration: 50 * time.Millisecond, MaxBytes: 1024, MaxEvents: 10,
	})
	if err != nil {
		t.Fatalf("invoke stream: %v", err)
	}
	sample, ok := result.(engine.StreamSample)
	if !ok {
		t.Fatalf("unexpected result %#v", result)
	}
	if sample.RouteID != "tester.logs" || sample.Kind != string(plugin.StreamLogs) || !strings.Contains(sample.Data, "tail=2 first") {
		t.Fatalf("unexpected sample: %+v", sample)
	}

	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID == "tester.logs" && r.Result == models.AuditAllowed {
			if r.Source != audit.SourceAI || r.TurnID != "turn-stream" {
				t.Fatalf("audit source/turn = %q/%q, want ai/turn-stream", r.Source, r.TurnID)
			}
			return
		}
	}
	t.Fatal("missing allowed audit row for tester.logs")
}

func TestInvokeStreamRejectsPrivilegedStream(t *testing.T) {
	h := newHarness(t)
	_, err := h.srv.InvokeStream(context.Background(), h.user(t, "op"), "c-op", "tester.desk", nil, engine.StreamSampleOptions{})
	if !errors.Is(err, policy.ErrForbidden) && !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("privileged stream: want forbidden, got %v", err)
	}
}

func TestHTTPDispatchRecordsHTTPSource(t *testing.T) {
	h := newHarness(t)
	if resp := h.do(t, "GET", "/api/connections/c-op/x/tester.list", "op", nil); resp.Status != 200 {
		t.Fatalf("want 200, got %d", resp.Status)
	}
	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID == "tester.list" && r.Result == models.AuditAllowed {
			if r.Source != audit.SourceHTTP {
				t.Fatalf("http audit source = %q, want http", r.Source)
			}
			return
		}
	}
	t.Fatal("missing allowed audit row")
}

func TestInvokeRouteAuditsHandlerDetailUnderPathParams(t *testing.T) {
	h := newHarness(t)
	_, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.detail", map[string]string{"name": "real"}, nil, "")
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("invoke tester.detail: %v", err)
	}
	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID != "tester.detail" {
			continue
		}
		if r.Params["target"] != "/srv/a.txt" || r.Params["name"] != "real" {
			t.Fatalf("audit params = %v, want the handler's target and the path's name", r.Params)
		}
		if _, ok := r.Params["connection"]; ok {
			t.Fatalf("a handler set a reserved audit key: %v", r.Params)
		}
		if _, ok := r.Params["Actor_ID"]; ok {
			t.Fatalf("a handler set a reserved audit key: %v", r.Params)
		}
		return
	}
	t.Fatal("missing audit row for tester.detail")
}
