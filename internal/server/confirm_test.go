package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func (h *harness) critical(t *testing.T, route, confirmation, body string) apiResp {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, h.ts.URL+"/api/connections/c-op/x/"+route, bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if confirmation != "" {
		req.Header.Set(plugin.ConfirmHeader, confirmation)
	}
	return h.doReq(t, req, "op")
}

func (h *harness) drop(t *testing.T, confirmation string, body string) apiResp {
	t.Helper()
	return h.critical(t, "tester.drop?p.name=orders", confirmation, body)
}

func confirmedAudit(t *testing.T, h *harness, route string, result models.AuditResult) []models.AuditEntry {
	t.Helper()
	var out []models.AuditEntry
	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID == route && r.Result == result {
			out = append(out, r)
		}
	}
	return out
}

type heldEnvelope struct {
	Error        string
	Confirmation *struct {
		Expected string
		Action   string
		Targets  []string
		Count    int
		Context  []struct{ Name, Value, Target string }
		// Reversible is a pointer so a test tells false from absent.
		Reversible *bool
	}
}

func held(t *testing.T, resp apiResp) heldEnvelope {
	t.Helper()
	if resp.Status != http.StatusPreconditionRequired {
		t.Fatalf("status %d body %s, want 428", resp.Status, resp.Body)
	}
	var env heldEnvelope
	if err := json.Unmarshal(resp.Body, &env); err != nil || env.Confirmation == nil {
		t.Fatalf("428 without a confirmation prompt: %s", resp.Body)
	}
	return env
}

func TestCriticalRouteWithoutConfirmationIsHeldWithItsPrompt(t *testing.T) {
	h := newHarness(t)
	before := dropCalls.Load()
	env := held(t, h.drop(t, "", ""))
	if env.Confirmation.Expected != "orders" || env.Confirmation.Action != "tester.drop" || len(env.Confirmation.Targets) != 1 || env.Confirmation.Targets[0] != "orders" {
		t.Fatalf("prompt %+v", *env.Confirmation)
	}
	if c := env.Confirmation.Context; len(c) != 1 || c[0].Name != "name" || c[0].Value != "orders" || c[0].Target != "param" {
		t.Fatalf("prompt context %+v, want the request's params with the target marked", c)
	}
	if dropCalls.Load() != before {
		t.Fatal("the handler ran without a confirmation")
	}
	if rows := confirmedAudit(t, h, "tester.drop", models.AuditDenied); len(rows) != 1 || rows[0].Params["confirmed"] != "" {
		t.Fatalf("denied audit %+v", rows)
	}
}

// The probes of the security review: only the phrase the request itself
// calls for confirms it.
func TestOnlyTheRequestsOwnPhraseConfirmsIt(t *testing.T) {
	h := newHarness(t)
	before := dropCalls.Load()
	for _, typed := range []string{"x", "%E2%80%8B", "a%0Ab", "Orders", "order", "orders%E2%80%8Bx", "1"} {
		held(t, h.drop(t, typed, ""))
	}
	for _, tc := range []struct{ name, typed, body string }{
		{"comma string", "3", `{"ids":"a,b,c"}`},
		{"comma string, one id", "a", `{"ids":"a,b,c"}`},
		{"object items", "x", `{"ids":[{"id":"a"},{"id":"b"}]}`},
		{"single id", "x", `{"ids":["a"]}`},
		{"single id, its count", "1", `{"ids":["a"]}`},
		{"several ids, a name", "a", `{"ids":["a","b","c"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) { held(t, h.critical(t, "tester.prune", tc.typed, tc.body)) })
	}
	// A route with no input schema reads only its target, so a second list
	// is refused outright.
	for _, typed := range []string{"x", "1", "2", "3"} {
		if resp := h.critical(t, "tester.prune", typed, `{"ids":["a","b"],"cols":["c"]}`); resp.Status != http.StatusBadRequest {
			t.Fatalf("second list typed %q: status %d, want 400", typed, resp.Status)
		}
	}
	if dropCalls.Load() != before {
		t.Fatal("a probe ran the handler")
	}
	if n := len(confirmedAudit(t, h, "tester.drop", models.AuditAllowed)) + len(confirmedAudit(t, h, "tester.prune", models.AuditAllowed)); n != 0 {
		t.Fatalf("%d probes were audited as allowed", n)
	}
}

func TestTheExpectedPhraseRunsAndIsAudited(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct{ name, route, typed, body, want string }{
		{"path target", "tester.drop?p.name=orders", "orders", "", "orders"},
		{"spaced and zero-width", "tester.drop?p.name=orders", url.PathEscape(" ord\u200bers "), "", "orders"},
		{"one id", "tester.prune", "a", `{"ids":["a"]}`, "a"},
		{"several ids", "tester.prune", "3", `{"ids":["a","b","c"]}`, "3"},
		{"object items", "tester.prune", "2", `{"ids":[{"id":"a"},{"id":"b"}]}`, "2"},
		{"comma string", "tester.prune", "a%2Cb%2Cc", `{"ids":"a,b,c"}`, "a,b,c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := dropCalls.Load()
			resp := h.critical(t, tc.route, tc.typed, tc.body)
			if resp.Status != http.StatusOK || dropCalls.Load() != before+1 {
				t.Fatalf("status %d body %s", resp.Status, resp.Body)
			}
		})
	}
	rows := append(confirmedAudit(t, h, "tester.drop", models.AuditAllowed), confirmedAudit(t, h, "tester.prune", models.AuditAllowed)...)
	got := map[string]bool{}
	for _, r := range rows {
		got[r.Params["confirmed"]] = true
	}
	for _, want := range []string{"orders", "a", "3", "2", "a,b,c"} {
		if !got[want] {
			t.Fatalf("audit %v lacks the expected phrase %q", got, want)
		}
	}
}

func TestHeldListSaysHowManyAndWhich(t *testing.T) {
	h := newHarness(t)
	env := held(t, h.critical(t, "tester.prune", "", `{"ids":["a","b","c"]}`))
	c := env.Confirmation
	if c.Expected != "3" || c.Count != 3 || strings.Join(c.Targets, ",") != "a,b,c" {
		t.Fatalf("prompt %+v", *c)
	}
	if resp := h.critical(t, "tester.prune", "", `{"ids":[]}`); resp.Status != http.StatusBadRequest {
		t.Fatalf("an empty list: status %d, want 400", resp.Status)
	}
}

// The phrase is the caller's text: an oversize one is refused and no error
// repeats it.
func TestConfirmationHeaderIsBounded(t *testing.T) {
	h := newHarness(t)
	long := strings.Repeat("a", plugin.ConfirmHeaderMaxBytes+1)
	resp := h.drop(t, long, "")
	if resp.Status != http.StatusBadRequest || strings.Contains(string(resp.Body), "aaaa") {
		t.Fatalf("status %d body %s, want 400 without the phrase", resp.Status, resp.Body)
	}
	resp = h.drop(t, "%zz", "")
	var env struct{ Error string }
	_ = json.Unmarshal(resp.Body, &env)
	if resp.Status != http.StatusBadRequest || strings.Contains(env.Error, "%zz") {
		t.Fatalf("status %d error %q, want 400 without the phrase", resp.Status, env.Error)
	}
}

// The AI path confirms through the user's approval, never through anything
// the call carries: a body that names the header confirms nothing.
func TestInvokeRouteCriticalNeedsTheApprovedConfirmation(t *testing.T) {
	h := newHarness(t)
	body := []byte(`{"X-ShellCN-Confirm":"orders","confirmed":"orders"}`)
	_, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.drop", map[string]string{"name": "orders"}, body, "")
	if err == nil || !strings.Contains(err.Error(), "confirmation required") {
		t.Fatalf("err = %v, want confirmation required", err)
	}
	if _, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.drop", map[string]string{"name": "orders"}, nil, "x"); err == nil {
		t.Fatal("a wrong phrase confirmed the AI call")
	}
	if _, err := h.srv.InvokeRoute(context.Background(), h.user(t, "op"), "c-op", "tester.drop", map[string]string{"name": "orders"}, nil, "orders"); err != nil {
		t.Fatalf("approved: %v", err)
	}
}

// A download is fetched by navigation, which cannot carry the typed
// confirmation, so no ticket is minted for a critical route.
func TestNoDownloadTicketForACriticalRoute(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections/c-op/downloads", "op", strings.NewReader(`{"routeId":"tester.drop","params":{"name":"orders"}}`))
	if resp.Status != http.StatusBadRequest || !strings.Contains(string(resp.Body), "cannot carry its typed confirmation") {
		t.Fatalf("status %d body %s", resp.Status, resp.Body)
	}
}

// A struct bind matches JSON keys case-insensitively and keeps the last, so
// a second key differing only by case could make the handler act on more
// than the confirmed target; such a body is refused before anything runs.
func TestABodyKeyDifferingOnlyByCaseCannotSteerTheTarget(t *testing.T) {
	h := newHarness(t)
	before := dropCalls.Load()
	for _, body := range []string{
		`{"ids":["a"],"IDS":["a","b","c"]}`,
		`{"IDS":["a","b","c"],"ids":["a"]}`,
		`{"ids":["a"],"Ids":["b"]}`,
		`{"ids":["a"],"extra":["b"]}`,
	} {
		for _, typed := range []string{"a", "3", "1"} {
			if resp := h.critical(t, "tester.prune", typed, body); resp.Status != http.StatusBadRequest {
				t.Fatalf("%s typed %q: status %d %s, want 400", body, typed, resp.Status, resp.Body)
			}
		}
	}
	if dropCalls.Load() != before {
		t.Fatal("a body with a case-variant target key ran")
	}
	if resp := h.critical(t, "tester.prune", "a", `{"ids":["a"]}`); resp.Status != http.StatusOK {
		t.Fatalf("exact body: status %d %s", resp.Status, resp.Body)
	}
}

func TestATargetOfOnlyInvisibleCharactersIsRefused(t *testing.T) {
	h := newHarness(t)
	for _, name := range []string{"%E2%80%8B", "%E2%80%8B%E2%80%8C", "%20"} {
		if resp := h.critical(t, "tester.drop?p.name="+name, "x", ""); resp.Status != http.StatusBadRequest {
			t.Fatalf("name %s: status %d %s, want 400", name, resp.Status, resp.Body)
		}
	}
}

func TestTheHeldPromptNeverEchoesAnUndeclaredParam(t *testing.T) {
	h := newHarness(t)
	resp := h.critical(t, "tester.drop?p.name=orders&p.password=hunter2&p.token=s3cret", "", "")
	env := held(t, resp)
	if c := env.Confirmation.Context; len(c) != 1 || c[0].Name != "name" {
		t.Fatalf("prompt context %+v, want only the declared path param", c)
	}
	if bytes.Contains(resp.Body, []byte("hunter2")) || bytes.Contains(resp.Body, []byte("s3cret")) {
		t.Fatalf("the 428 echoed an undeclared param: %s", resp.Body)
	}
}

func TestAReversibleCriticalRouteStillAsksAndSaysItCanBeUndone(t *testing.T) {
	h := newHarness(t)
	env := held(t, h.critical(t, "tester.rollback?p.name=web", "", ""))
	if env.Confirmation.Expected != "web" || env.Confirmation.Reversible == nil || !*env.Confirmation.Reversible {
		t.Fatalf("prompt %+v, want the phrase asked and reversible said", *env.Confirmation)
	}
	if resp := h.critical(t, "tester.rollback?p.name=web", "web", ""); resp.Status != http.StatusOK {
		t.Fatalf("confirmed rollback: status %d body %s", resp.Status, resp.Body)
	}
	if drop := held(t, h.drop(t, "", "")); drop.Confirmation.Reversible != nil {
		t.Fatalf("an irreversible route's prompt says reversible: %v", *drop.Confirmation.Reversible)
	}
}
