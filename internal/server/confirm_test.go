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

func (h *harness) drop(t *testing.T, confirmation string, body string) apiResp {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, h.ts.URL+"/api/connections/c-op/x/tester.drop?p.name=orders", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if confirmation != "" {
		req.Header.Set(plugin.ConfirmHeader, confirmation)
	}
	return h.doReq(t, req, "op")
}

func confirmedAudit(t *testing.T, h *harness, result models.AuditResult) []models.AuditEntry {
	t.Helper()
	var out []models.AuditEntry
	for _, r := range auditRows(t, h, "c-op") {
		if r.RouteID == "tester.drop" && r.Result == result {
			out = append(out, r)
		}
	}
	return out
}

func TestCriticalRouteWithoutConfirmationIsPreconditionRequired(t *testing.T) {
	h := newHarness(t)
	before := dropCalls.Load()
	resp := h.drop(t, "", "")
	if resp.Status != http.StatusPreconditionRequired {
		t.Fatalf("status %d body %s, want 428", resp.Status, resp.Body)
	}
	if dropCalls.Load() != before {
		t.Fatal("the handler ran without a confirmation")
	}
	if len(confirmedAudit(t, h, models.AuditDenied)) != 1 {
		t.Fatal("the refused critical call was not audited as denied")
	}
}

func TestCriticalRouteRunsWithTheTypedConfirmationAndAuditsIt(t *testing.T) {
	h := newHarness(t)
	before := dropCalls.Load()
	resp := h.drop(t, url.PathEscape("orders ünicode"), "")
	if resp.Status != http.StatusOK {
		t.Fatalf("status %d body %s", resp.Status, resp.Body)
	}
	if dropCalls.Load() != before+1 {
		t.Fatal("the confirmed handler did not run")
	}
	rows := confirmedAudit(t, h, models.AuditAllowed)
	if len(rows) != 1 || rows[0].Params["confirmed"] != "orders ünicode" {
		t.Fatalf("audit rows %+v, want the confirmation recorded", rows)
	}
}

// A request naming several targets in its one list is confirmed by their
// number; a single target by any typed phrase.
func TestCriticalConfirmationOfSeveralTargetsIsTheirCount(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		name, confirmation, body string
		status                   int
	}{
		{"list, name typed", "orders", `{"ids":["a","b","c"]}`, http.StatusPreconditionRequired},
		{"list, count typed", "3", `{"ids":["a","b","c"]}`, http.StatusOK},
		{"one listed target", "orders", `{"ids":["a"]}`, http.StatusOK},
		{"two lists", "orders", `{"ids":["a","b"],"tags":["x","y"]}`, http.StatusOK},
		{"single target", "orders", `{"cascade":true}`, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := h.drop(t, tc.confirmation, tc.body)
			if resp.Status != tc.status {
				t.Fatalf("status %d body %s, want %d", resp.Status, resp.Body, tc.status)
			}
			if tc.status == http.StatusPreconditionRequired && !strings.Contains(string(resp.Body), `"confirmCount":3`) {
				t.Fatalf("the held list does not say how many to confirm: %s", resp.Body)
			}
		})
	}
}

// The phrase is the caller's text: an oversize one is refused, control
// characters never reach the audit, and no error repeats it.
func TestConfirmationHeaderIsBoundedAndCleaned(t *testing.T) {
	h := newHarness(t)
	long := strings.Repeat("a", plugin.ConfirmHeaderMaxBytes+1)
	resp := h.drop(t, long, "")
	if resp.Status != http.StatusBadRequest || strings.Contains(string(resp.Body), "aaaa") {
		t.Fatalf("status %d body %s, want 400 without the phrase", resp.Status, resp.Body)
	}

	resp = h.drop(t, url.PathEscape("orders\x1b[31m\n"), "")
	if resp.Status != http.StatusOK {
		t.Fatalf("status %d body %s", resp.Status, resp.Body)
	}
	rows := confirmedAudit(t, h, models.AuditAllowed)
	if len(rows) != 1 || rows[0].Params["confirmed"] != "orders[31m" {
		t.Fatalf("audit rows %+v, want control characters stripped", rows)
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
