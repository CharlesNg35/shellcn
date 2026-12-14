package server_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
)

func seedAudit(t *testing.T, h *harness, user string, n int, result models.AuditResult, at time.Time) {
	t.Helper()
	for i := range n {
		if err := h.store.Audit.Append(context.Background(), &models.AuditEntry{
			ID: fmt.Sprintf("%s-%s-%05d", user, result, i), Time: at, UserID: user, Event: "seed.event",
			Risk: "safe", Result: result, Params: map[string]string{"n": fmt.Sprint(i)},
			Error: "internal detail", RemoteAddr: "203.0.113.9",
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func readCSV(t *testing.T, body []byte) [][]string {
	t.Helper()
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(body), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatalf("csv: %v (%s)", err, body)
	}
	return recs
}

func auditExports(t *testing.T, h *harness) []models.AuditEntry {
	t.Helper()
	rows, _ := h.store.Audit.List(context.Background(), store.AuditFilter{Event: "audit.export"})
	return rows
}

// A user exports their own activity across several export pages: every row,
// only theirs, no internal error text, and one audit.export row.
func TestAUserExportsTheirOwnActivity(t *testing.T) {
	h := newHarness(t)
	past := time.Now().Add(-time.Hour)
	seedAudit(t, h, "viewer", 2300, models.AuditAllowed, past)
	seedAudit(t, h, "op", 5, models.AuditAllowed, past)

	resp := h.do(t, http.MethodGet, "/api/audit/me/export?format=csv&event=seed", "viewer", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("export: %d %s", resp.Status, resp.Body)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "audit-viewer") || !strings.HasSuffix(strings.TrimSuffix(cd, `"`), ".csv") {
		t.Fatalf("content disposition %q", cd)
	}
	recs := readCSV(t, resp.Body)
	if got := strings.Join(recs[0], ","); got != "time,event,risk,result,connectionId,remoteAddr,params" {
		t.Fatalf("header %q", got)
	}
	if len(recs)-1 != 2300 {
		t.Fatalf("rows %d, want 2300", len(recs)-1)
	}
	seen := map[string]bool{}
	for _, r := range recs[1:] {
		if seen[r[6]] {
			t.Fatalf("row %s exported twice", r[6])
		}
		seen[r[6]] = true
	}
	if strings.Contains(string(resp.Body), "internal detail") {
		t.Fatal("a user's own export carries the internal error text")
	}
	rows := auditExports(t, h)
	if len(rows) != 1 || rows[0].UserID != "viewer" || rows[0].Result != models.AuditAllowed ||
		rows[0].Params["rows"] != "2300" || rows[0].Params["outcome"] != "complete" || rows[0].Params["subject"] != "viewer" {
		t.Fatalf("audit %+v", rows)
	}
}

// An admin's export of a user carries the error column and honours the
// filters; anyone else is refused.
func TestAnAdminExportsAUsersAuditWithErrorsAndFilters(t *testing.T) {
	h := newHarness(t)
	past := time.Now().Add(-time.Hour)
	seedAudit(t, h, "op", 3, models.AuditAllowed, past)
	seedAudit(t, h, "op", 2, models.AuditDenied, past)

	resp := h.do(t, http.MethodGet, "/api/admin/users/op/audit/export?format=ndjson&result=denied", "admin", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("export: %d %s", resp.Status, resp.Body)
	}
	lines := strings.Split(strings.TrimSpace(string(resp.Body)), "\n")
	if len(lines) != 2 {
		t.Fatalf("denied rows %d, want 2: %s", len(lines), resp.Body)
	}
	var row map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &row); err != nil {
		t.Fatal(err)
	}
	if row["result"] != "denied" || row["error"] != "internal detail" {
		t.Fatalf("row %v", row)
	}
	if rows := auditExports(t, h); len(rows) != 1 || rows[0].UserID != "admin" || rows[0].Risk != "privileged" || rows[0].Params["subject"] != "op" {
		t.Fatalf("audit %+v", rows)
	}

	if r := h.do(t, http.MethodGet, "/api/admin/users/op/audit/export", "op2", nil); r.Status != http.StatusForbidden {
		t.Fatalf("a non-admin exporting another user's audit: %d", r.Status)
	}
	if r := h.do(t, http.MethodGet, "/api/admin/users/nobody/audit/export", "admin", nil); r.Status != http.StatusNotFound {
		t.Fatalf("an unknown user: %d", r.Status)
	}
}

func TestAnAuditExportRefusesABadRequest(t *testing.T) {
	h := newHarness(t)
	for _, q := range []string{"format=xlsx", "since=yesterday"} {
		if r := h.do(t, http.MethodGet, "/api/audit/me/export?"+q, "viewer", nil); r.Status != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", q, r.Status, r.Body)
		}
	}
}

// Rows written after the export starts are outside its window, so they
// cannot shift the offset pages or appear in the file.
func TestAnAuditExportEndsItsWindowWhenItStarts(t *testing.T) {
	h := newHarness(t)
	seedAudit(t, h, "viewer", 3, models.AuditAllowed, time.Now().Add(time.Hour))
	resp := h.do(t, http.MethodGet, "/api/audit/me/export?event=seed", "viewer", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("export: %d %s", resp.Status, resp.Body)
	}
	if recs := readCSV(t, resp.Body); len(recs) != 1 {
		t.Fatalf("rows after the window: %d", len(recs)-1)
	}
}
