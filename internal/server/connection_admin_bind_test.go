package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
)

func adminSetRoots(t *testing.T, h *harness, id, roots string) {
	t.Helper()
	ctx := context.Background()
	_ = h.store.Grants.Create(ctx, &models.Grant{ID: "g-roots-" + id, ConnectionID: id, SubjectID: "admin", Access: models.AccessView})
	if resp := h.saveConn(t, "/api/connections/"+id, "admin", `{"config":{"roots":`+jsonString(roots)+`}}`); resp.Status != http.StatusOK {
		t.Fatalf("admin setting roots: %d (%s)", resp.Status, resp.Body)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func rootsOf(t *testing.T, h *harness, id string) string {
	t.Helper()
	conn, err := h.store.Connections.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return str(conn.Config["roots"])
}

func TestOwnerMovingTheConnectionClearsAdminSettings(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	newConn := func() string {
		return createConnID(t, h.do(t, http.MethodPost, "/api/connections", "op",
			strings.NewReader(`{"name":"bind","protocol":"tester","transport":"direct","config":{"host":"h","password":"pw"}}`)))
	}

	id := newConn()
	adminSetRoots(t, h, id, "/srv/stacks")
	for _, body := range []string{
		`{"name":"renamed","transport":"direct","config":{"host":"h","roots":"/srv/stacks"}}`,
		`{"name":"renamed","transport":"direct","config":{"host":"h","roots":"/srv/stacks","password":"rotated"}}`,
	} {
		if resp := h.saveConn(t, "/api/connections/"+id, "op", body); resp.Status != http.StatusOK {
			t.Fatalf("%s: %d (%s)", body, resp.Status, resp.Body)
		}
		if got := rootsOf(t, h, id); got != "/srv/stacks" {
			t.Fatalf("a save reaching the same target cleared the roots (%s): %q", body, got)
		}
	}

	for name, body := range map[string]string{
		"another host":      `{"name":"renamed","transport":"direct","config":{"host":"elsewhere","roots":"/srv/stacks"}}`,
		"another setting":   `{"name":"renamed","transport":"direct","config":{"host":"h","read_only":false,"roots":"/srv/stacks"}}`,
		"another transport": `{"name":"renamed","transport":"agent","config":{"roots":"/srv/stacks"}}`,
	} {
		id := newConn()
		adminSetRoots(t, h, id, "/srv/stacks")
		resp := h.saveConn(t, "/api/connections/"+id, "op", body)
		if resp.Status != http.StatusOK || !strings.Contains(string(resp.Body), `"adminSettingsCleared":["Host roots"]`) {
			t.Fatalf("%s: want 200 naming the cleared setting, got %d (%s)", name, resp.Status, resp.Body)
		}
		if got := rootsOf(t, h, id); got != "" {
			t.Fatalf("%s: roots survived the move: %q", name, got)
		}
		rows, _ := h.store.Audit.List(ctx, store.AuditFilter{Event: "connection.update", ConnectionID: id})
		var audited bool
		for _, row := range rows {
			audited = audited || (row.UserID == "op" && row.Risk == "privileged" && row.Params["admin_only_changes"] == `roots: "/srv/stacks" -> ""`)
		}
		if !audited {
			t.Fatalf("%s: the cleared roots were not audited: %+v", name, rows)
		}
	}

	id = createConnID(t, h.do(t, http.MethodPost, "/api/connections", "admin",
		strings.NewReader(`{"name":"own","protocol":"tester","transport":"direct","config":{"host":"h","roots":"/srv"}}`)))
	if resp := h.saveConn(t, "/api/connections/"+id, "admin", `{"name":"own","transport":"direct","config":{"host":"h2","roots":"/srv/new"}}`); resp.Status != http.StatusOK {
		t.Fatalf("admin owner moving and re-setting roots: %d (%s)", resp.Status, resp.Body)
	}
	if got := rootsOf(t, h, id); got != "/srv/new" {
		t.Fatalf("roots an administrator set with the move were cleared: %q", got)
	}
}

func TestEnrollingAnAgentClearsAdminSettings(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := createConnID(t, h.do(t, http.MethodPost, "/api/connections", "op",
		strings.NewReader(`{"name":"agent","protocol":"tester","transport":"agent","config":{}}`)))
	adminSetRoots(t, h, id, "/srv/stacks")
	if resp := h.do(t, http.MethodPost, "/api/connections/"+id+"/agent/enrollments", "op", nil); resp.Status != http.StatusCreated {
		t.Fatalf("enroll: %d (%s)", resp.Status, resp.Body)
	}
	if got := rootsOf(t, h, id); got != "" {
		t.Fatalf("roots survived a new agent: %q", got)
	}
	rows, _ := h.store.Audit.List(ctx, store.AuditFilter{Event: "connection.update", ConnectionID: id})
	var audited bool
	for _, row := range rows {
		audited = audited || (row.Params["reason"] == "agent enrolled" && row.Params["admin_only_changes"] == `roots: "/srv/stacks" -> ""`)
	}
	if !audited {
		t.Fatalf("the cleared roots were not audited: %+v", rows)
	}
}

func TestDuplicateCopiesNoAdminSettings(t *testing.T) {
	h := newHarness(t)
	id := createConnID(t, h.do(t, http.MethodPost, "/api/connections", "admin",
		strings.NewReader(`{"name":"src","protocol":"tester","transport":"direct","config":{"host":"h","roots":"/srv"}}`)))
	resp := h.do(t, http.MethodPost, "/api/connections/"+id+"/duplicate", "admin", nil)
	if resp.Status != http.StatusCreated {
		t.Fatalf("duplicate: %d (%s)", resp.Status, resp.Body)
	}
	if got := rootsOf(t, h, createConnID(t, resp)); got != "" {
		t.Fatalf("the copy kept the admin-only roots: %q", got)
	}
	if got := rootsOf(t, h, id); got != "/srv" {
		t.Fatalf("the source lost its roots: %q", got)
	}
}

func TestConnectionSavesMustNameANumericVersion(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := createConnID(t, h.do(t, http.MethodPost, "/api/connections", "op",
		strings.NewReader(`{"name":"v","protocol":"tester","transport":"direct","config":{"host":"h"}}`)))
	_ = h.store.Grants.Create(ctx, &models.Grant{ID: "g-v", ConnectionID: id, SubjectID: "admin", Access: models.AccessView})
	for _, tc := range []struct{ user, body string }{
		{"op", `{"name":"v2","config":{"host":"h"}}`},
		{"op", `{"name":"v2","version":null,"config":{"host":"h"}}`},
		{"op", `{"name":"v2","version":"0","config":{"host":"h"}}`},
		{"admin", `{"config":{"roots":"/srv"}}`},
		{"admin", `{"version":null,"config":{"roots":"/srv"}}`},
		{"admin", `{"version":"x","config":{"roots":"/srv"}}`},
		{"admin", `{"version":0.5,"config":{"roots":"/srv"}}`},
	} {
		resp := h.do(t, http.MethodPut, "/api/connections/"+id, tc.user, strings.NewReader(tc.body))
		if resp.Status != http.StatusBadRequest {
			t.Errorf("%s %s: want 400, got %d (%s)", tc.user, tc.body, resp.Status, resp.Body)
		}
	}
	if resp := h.do(t, http.MethodPut, "/api/connections/"+id, "op", strings.NewReader(`{"name":"v"}`)); !strings.Contains(string(resp.Body), "version") {
		t.Fatalf("a save without a version should say what is missing: %s", resp.Body)
	}
	if conn, _ := h.store.Connections.Get(ctx, id); conn.Version != 0 || conn.Name != "v" {
		t.Fatalf("a refused save was stored: %+v", conn)
	}
}
