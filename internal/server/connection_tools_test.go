package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// dialPlugin checks the password like a database would, then dials the host,
// so tests see both an auth failure and a real refused TCP connect.
type dialPlugin struct{}

func (dialPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "dialer", Version: "0", Title: "Dialer",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Config: plugin.Schema{Groups: []plugin.Group{{Name: "Basic", Fields: []plugin.Field{
			{Key: "host", Label: "Host", Type: plugin.FieldText, Required: true},
			{Key: "password", Label: "Password", Type: plugin.FieldPassword, Secret: true},
			{
				Key: "credential_id", Label: "Credential", Type: plugin.FieldCredentialRef,
				Credential: &plugin.CredentialSelector{Kind: plugin.CredentialKindDBPassword},
			},
		}}}},
	}
}

func (dialPlugin) Routes() []plugin.Route { return nil }

func (dialPlugin) Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	if cfg.Config["password"] != "s3cret" {
		return nil, fmt.Errorf("%w: FATAL: password authentication failed for user \"app\" (SQLSTATE 28P01)", plugin.ErrUnavailable)
	}
	if cfg.Config["host"] == "untrusted" {
		return nil, &plugin.UntrustedError{Challenge: plugin.TrustChallenge{Field: "cert", Kind: "certificate", Value: "AB:CD"}}
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", fmt.Sprint(cfg.Config["host"]))
	if err != nil {
		return nil, fmt.Errorf("%w: ping: %w", plugin.ErrUnavailable, err)
	}
	_ = conn.Close()
	return fakeSess{}, nil
}

func withDialPlugin(d *server.Deps) { d.Plugins.MustRegister(dialPlugin{}) }

type testResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Cause     string `json:"cause"`
	Message   string `json:"message"`
	Trust     *struct {
		Field string `json:"field"`
		Value string `json:"value"`
	} `json:"trust"`
}

func decodeTest(t *testing.T, resp apiResp) testResult {
	t.Helper()
	if resp.Status != http.StatusOK {
		t.Fatalf("status = %d (%s)", resp.Status, resp.Body)
	}
	var out testResult
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		t.Fatalf("decode %s: %v", resp.Body, err)
	}
	return out
}

func listenerAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	return ln.Addr().String()
}

func countConnections(t *testing.T, h *harness) int {
	t.Helper()
	all, err := h.store.Connections.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

func TestConnectionTestSucceedsWithoutStoringAnything(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	before := countConnections(t, h)
	addr := listenerAddr(t)
	res := decodeTest(t, h.do(t, http.MethodPost, "/api/connections/test", "op",
		strings.NewReader(fmt.Sprintf(`{"protocol":"dialer","transport":"direct","config":{"host":%q,"password":"s3cret"}}`, addr))))
	if !res.OK || res.Cause != "" || res.Message != "" {
		t.Fatalf("result = %+v", res)
	}
	if after := countConnections(t, h); after != before {
		t.Fatalf("connections stored by a test: %d -> %d", before, after)
	}
	rows, err := h.store.Audit.List(context.Background(), store.AuditFilter{Event: "connection.test"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("audit rows = %d (%v)", len(rows), err)
	}
	if rows[0].Result != models.AuditAllowed || rows[0].Params["host"] != addr || rows[0].Params["protocol"] != "dialer" {
		t.Fatalf("audit row = %+v", rows[0])
	}
	for k, v := range rows[0].Params {
		if k == "password" || strings.Contains(v, "s3cret") {
			t.Fatalf("audit params leak a secret: %#v", rows[0].Params)
		}
	}
}

func TestConnectionTestReportsCause(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	refused := decodeTest(t, h.do(t, http.MethodPost, "/api/connections/test", "op",
		strings.NewReader(`{"protocol":"dialer","transport":"direct","config":{"host":"127.0.0.1:1","password":"s3cret"}}`)))
	if refused.OK || refused.Cause != "refused" || strings.HasPrefix(refused.Message, "unavailable:") || !strings.Contains(refused.Message, "connection refused") {
		t.Fatalf("refused result = %+v", refused)
	}
	auth := decodeTest(t, h.do(t, http.MethodPost, "/api/connections/test", "op",
		strings.NewReader(`{"protocol":"dialer","transport":"direct","config":{"host":"127.0.0.1:1","password":"wrong"}}`)))
	if auth.OK || auth.Cause != "auth" || strings.Contains(auth.Message, "wrong") {
		t.Fatalf("auth result = %+v", auth)
	}
	rows, _ := h.store.Audit.List(context.Background(), store.AuditFilter{Event: "connection.test"})
	if len(rows) != 2 || rows[0].Result != models.AuditError {
		t.Fatalf("audit rows = %+v", rows)
	}
}

func TestConnectionTestUsesStoredSecretsOfAnExistingConnection(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	addr := listenerAddr(t)
	created := h.do(t, http.MethodPost, "/api/connections", "op",
		strings.NewReader(fmt.Sprintf(`{"name":"db","protocol":"dialer","transport":"direct","config":{"host":%q,"password":"s3cret"}}`, addr)))
	if created.Status != http.StatusCreated {
		t.Fatalf("create: %d (%s)", created.Status, created.Body)
	}
	var conn struct{ ID string }
	_ = json.Unmarshal(created.Body, &conn)
	body := fmt.Sprintf(`{"protocol":"dialer","transport":"direct","connectionId":%q,"config":{"host":%q}}`, conn.ID, addr)
	if res := decodeTest(t, h.do(t, http.MethodPost, "/api/connections/test", "op", strings.NewReader(body))); !res.OK {
		t.Fatalf("stored secret not used: %+v", res)
	}
	stored, _ := h.store.Connections.Get(context.Background(), conn.ID)
	if stored.Config["host"] != addr || len(stored.Secrets["password"]) == 0 {
		t.Fatalf("test changed the stored connection: %+v", stored)
	}
}

func TestConnectionTestAuthorizationAndValidation(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	post := func(user, body string) apiResp {
		return h.do(t, http.MethodPost, "/api/connections/test", user, strings.NewReader(body))
	}
	if resp := post("viewer", `{"protocol":"dialer","config":{"host":"x:1"}}`); resp.Status != http.StatusForbidden {
		t.Fatalf("viewer: want 403, got %d (%s)", resp.Status, resp.Body)
	}
	if resp := post("op", `{"protocol":"tester","connectionId":"c-view","config":{"host":"x"}}`); resp.Status != http.StatusForbidden {
		t.Fatalf("someone else's connection: want 403, got %d (%s)", resp.Status, resp.Body)
	}
	if resp := post("op", `{"protocol":"dialer","connectionId":"c-op","config":{"host":"x"}}`); resp.Status != http.StatusForbidden {
		t.Fatalf("protocol mismatch: want 403, got %d (%s)", resp.Status, resp.Body)
	}
	resp := post("op", `{"protocol":"dialer","transport":"direct","config":{}}`)
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("missing host: want 400, got %d (%s)", resp.Status, resp.Body)
	}
	if body := decodeFieldErrors(t, resp); len(body.Fields) != 1 || body.Fields[0].Field != "host" {
		t.Fatalf("fields = %#v", body.Fields)
	}
}

func TestConnectionTestIsRateLimitedPerUser(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	limited := 0
	for range 15 {
		resp := h.do(t, http.MethodPost, "/api/connections/test", "op",
			strings.NewReader(`{"protocol":"dialer","transport":"direct","config":{"host":"127.0.0.1:1","password":"x"}}`))
		if resp.Status == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("15 rapid tests were never rate limited")
	}
}

func TestConnectionSessionErrorCarriesCause(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	_ = h.store.Connections.Create(context.Background(), &models.Connection{
		ID: "c-dial", Name: "dial", Protocol: "dialer", OwnerID: "op", Transport: "direct",
		Config: map[string]any{"host": "127.0.0.1:1"},
	})
	resp := h.do(t, http.MethodPost, "/api/connections/c-dial/session", "op", nil)
	var body struct {
		State string `json:"state"`
		Cause string `json:"cause"`
	}
	_ = json.Unmarshal(resp.Body, &body)
	if body.Cause != "auth" {
		t.Fatalf("session open: %d %s", resp.Status, resp.Body)
	}
	status := h.do(t, http.MethodGet, "/api/connections/c-dial/session", "op", nil)
	_ = json.Unmarshal(status.Body, &body)
	if body.State == "error" && body.Cause != "auth" {
		t.Fatalf("session status without cause: %s", status.Body)
	}
}

func TestConnectionHealthIsKeptOnTheServer(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	_ = h.store.Connections.Create(context.Background(), &models.Connection{
		ID: "c-dial", Name: "dial", Protocol: "dialer", OwnerID: "op", Transport: "direct",
		Config: map[string]any{"host": "127.0.0.1:1"},
	})
	h.do(t, http.MethodPost, "/api/connections/c-dial/session", "op", nil)
	list := h.do(t, http.MethodGet, "/api/connections", "op", nil)
	var rows []struct {
		ID          string `json:"id"`
		Health      string `json:"health"`
		HealthCause string `json:"healthCause"`
	}
	if err := json.Unmarshal(list.Body, &rows); err != nil {
		t.Fatalf("list: %d %s", list.Status, list.Body)
	}
	for _, row := range rows {
		want := ""
		if row.ID == "c-dial" {
			want = "error"
		}
		if row.Health != want || (want != "" && row.HealthCause != "auth") {
			t.Fatalf("health of %s = %+v, want %q", row.ID, row, want)
		}
	}
	placements, _ := h.store.ConnectionPlacements.ListByUser(context.Background(), "op")
	if len(placements) != 1 || placements[0].HealthAt == nil {
		t.Fatalf("placements = %+v", placements)
	}
}

type summary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Environment string `json:"environment"`
	Favorite    bool   `json:"favorite"`
	Access      string `json:"access"`
	CanManage   bool   `json:"canManage"`
	OwnerName   string `json:"ownerName"`
	SharedWith  bool   `json:"sharedWithMe"`
	SharedBy    bool   `json:"sharedByMe"`
}

func listConnections(t *testing.T, h *harness, user string) map[string]summary {
	t.Helper()
	resp := h.do(t, http.MethodGet, "/api/connections", user, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("list: %d (%s)", resp.Status, resp.Body)
	}
	var list []summary
	if err := json.Unmarshal(resp.Body, &list); err != nil {
		t.Fatal(err)
	}
	out := make(map[string]summary, len(list))
	for _, c := range list {
		out[c.ID] = c
	}
	return out
}

func TestDuplicateConnectionCopiesSecretsAndPicksAFreeName(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	ctx := context.Background()
	created := h.do(t, http.MethodPost, "/api/connections", "op",
		strings.NewReader(`{"name":"db","protocol":"dialer","transport":"direct","environment":"prod","config":{"host":"h:1","password":"s3cret","credential_id":"cred-missing"}}`))
	if created.Status != http.StatusBadRequest && created.Status != http.StatusNotFound && created.Status != http.StatusForbidden {
		t.Fatalf("unusable credential accepted on create: %d", created.Status)
	}
	created = h.do(t, http.MethodPost, "/api/connections", "op",
		strings.NewReader(`{"name":"db","protocol":"dialer","transport":"direct","environment":"prod","config":{"host":"h:1","password":"s3cret"}}`))
	var src summary
	_ = json.Unmarshal(created.Body, &src)
	stored, _ := h.store.Connections.Get(ctx, src.ID)
	stored.Config["credential_id"] = "cred-missing"
	_ = h.store.Connections.Update(ctx, &stored)

	first := h.do(t, http.MethodPost, "/api/connections/"+src.ID+"/duplicate", "op", nil)
	if first.Status != http.StatusCreated {
		t.Fatalf("duplicate: %d (%s)", first.Status, first.Body)
	}
	var dup summary
	_ = json.Unmarshal(first.Body, &dup)
	if dup.ID == src.ID || dup.Name != "db (copy)" || dup.Environment != "prod" {
		t.Fatalf("duplicate = %+v", dup)
	}
	copied, _ := h.store.Connections.Get(ctx, dup.ID)
	if string(copied.Secrets["password"]) != string(stored.Secrets["password"]) || copied.OwnerID != "op" {
		t.Fatalf("secrets/owner not copied: %+v", copied)
	}
	if _, ok := copied.Config["credential_id"]; ok {
		t.Fatalf("unusable credential ref kept: %+v", copied.Config)
	}
	second := h.do(t, http.MethodPost, "/api/connections/"+src.ID+"/duplicate", "op", nil)
	var dup2 summary
	_ = json.Unmarshal(second.Body, &dup2)
	if dup2.Name != "db (copy 2)" {
		t.Fatalf("second duplicate name = %q", dup2.Name)
	}
	rows, _ := h.store.Audit.List(ctx, store.AuditFilter{Event: "connection.duplicate"})
	if len(rows) != 2 {
		t.Fatalf("duplicate audit rows = %d", len(rows))
	}
}

func TestDuplicateConnectionRequiresAdminAndCreate(t *testing.T) {
	h := newHarness(t)
	if resp := h.do(t, http.MethodPost, "/api/connections/c-view/duplicate", "op", nil); resp.Status != http.StatusForbidden {
		t.Fatalf("not owner: want 403, got %d", resp.Status)
	}
	if resp := h.do(t, http.MethodPost, "/api/connections/c-view/duplicate", "viewer", nil); resp.Status != http.StatusForbidden {
		t.Fatalf("viewer: want 403, got %d", resp.Status)
	}
}

func TestConnectionEnvironmentIsValidated(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections", "op",
		strings.NewReader(`{"name":"x","protocol":"tester","transport":"direct","environment":"qa","config":{"host":"h"}}`))
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("invalid environment: want 400, got %d (%s)", resp.Status, resp.Body)
	}
	resp = h.do(t, http.MethodPut, "/api/connections/c-op", "op",
		strings.NewReader(`{"name":"op","transport":"direct","environment":"staging","config":{"host":"h"}}`))
	if resp.Status != http.StatusOK || !strings.Contains(string(resp.Body), `"environment":"staging"`) {
		t.Fatalf("update environment: %d (%s)", resp.Status, resp.Body)
	}
	if got := listConnections(t, h, "op")["c-op"].Environment; got != "staging" {
		t.Fatalf("listed environment = %q", got)
	}
}

func TestConnectionFavoriteIsPerUserAndSurvivesLayout(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPut, "/api/connections/c-op/favorite", "op", strings.NewReader(`{"favorite":true}`))
	if resp.Status != http.StatusOK || string(resp.Body) != "{\"favorite\":true}\n" {
		t.Fatalf("favorite: %d (%s)", resp.Status, resp.Body)
	}
	layout := h.do(t, http.MethodPut, "/api/connections/layout", "op",
		strings.NewReader(`{"items":[{"connectionId":"c-op","sortOrder":3}],"folders":[]}`))
	if layout.Status != http.StatusOK {
		t.Fatalf("layout: %d (%s)", layout.Status, layout.Body)
	}
	if !listConnections(t, h, "op")["c-op"].Favorite {
		t.Fatal("favourite lost after a layout save")
	}
	if resp := h.do(t, http.MethodPut, "/api/connections/c-op/favorite", "viewer", strings.NewReader(`{"favorite":true}`)); resp.Status != http.StatusForbidden {
		t.Fatalf("viewer favourite on someone else's connection: want 403, got %d", resp.Status)
	}
	h.do(t, http.MethodPut, "/api/connections/c-op/favorite", "op", strings.NewReader(`{"favorite":false}`))
	if listConnections(t, h, "op")["c-op"].Favorite {
		t.Fatal("unfavourite ignored")
	}
}

type countingConnections struct {
	store.ConnectionStore
	calls *int
}

func (c countingConnections) Get(ctx context.Context, id string) (models.Connection, error) {
	*c.calls++
	return c.ConnectionStore.Get(ctx, id)
}

func (c countingConnections) GetMany(ctx context.Context, ids []string) ([]models.Connection, error) {
	*c.calls++
	return c.ConnectionStore.GetMany(ctx, ids)
}

func (c countingConnections) ListByOwner(ctx context.Context, owner string) ([]models.Connection, error) {
	*c.calls++
	return c.ConnectionStore.ListByOwner(ctx, owner)
}

type countingGrants struct {
	store.GrantStore
	calls *int
}

func (g countingGrants) Get(ctx context.Context, connID, subjectID string) (models.Grant, error) {
	*g.calls++
	return g.GrantStore.Get(ctx, connID, subjectID)
}

func (g countingGrants) ListByConnection(ctx context.Context, connID string) ([]models.Grant, error) {
	*g.calls++
	return g.GrantStore.ListByConnection(ctx, connID)
}

func (g countingGrants) ListByConnections(ctx context.Context, ids []string) ([]models.Grant, error) {
	*g.calls++
	return g.GrantStore.ListByConnections(ctx, ids)
}

func (g countingGrants) ListBySubject(ctx context.Context, subjectID string) ([]models.Grant, error) {
	*g.calls++
	return g.GrantStore.ListBySubject(ctx, subjectID)
}

func TestListConnectionsReturnsThousandsWithBoundedQueries(t *testing.T) {
	calls := 0
	h := newHarness(t, func(d *server.Deps) {
		d.Store.Connections = countingConnections{ConnectionStore: d.Store.Connections, calls: &calls}
		d.Store.Grants = countingGrants{GrantStore: d.Store.Grants, calls: &calls}
	})
	ctx := context.Background()
	const n = 1000
	for i := range n {
		id := fmt.Sprintf("bulk-%04d", i)
		_ = h.store.Connections.Create(ctx, &models.Connection{ID: id, Name: id, Protocol: "tester", OwnerID: "op", Transport: "direct"})
		if i%10 == 0 {
			_ = h.store.Grants.Create(ctx, &models.Grant{ID: "g-" + id, ConnectionID: id, SubjectID: "op2", Access: models.AccessView})
		}
		if i%7 == 0 {
			_ = h.store.Connections.Create(ctx, &models.Connection{ID: "theirs-" + id, Name: "theirs-" + id, Protocol: "tester", OwnerID: "op2", Transport: "direct"})
			_ = h.store.Grants.Create(ctx, &models.Grant{ID: "g2-" + id, ConnectionID: "theirs-" + id, SubjectID: "op", Access: models.AccessView})
		}
	}
	calls = 0
	started := time.Now()
	list := listConnections(t, h, "op")
	elapsed := time.Since(started)
	if want := n + 3 + (n+6)/7; len(list) != want {
		t.Fatalf("listed %d connections, want %d", len(list), want)
	}
	if calls > 6 {
		t.Fatalf("listing used %d connection/grant store calls; want a fixed handful", calls)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("listing %d connections took %s", len(list), elapsed)
	}
	theirs := list["theirs-bulk-0000"]
	if !strings.HasPrefix(theirs.Name, "theirs-") || !theirs.SharedWith || theirs.SharedBy ||
		theirs.CanManage || theirs.Access != string(models.AccessView) || theirs.OwnerName == "" {
		t.Fatalf("shared-with-me entry = %+v", theirs)
	}
	if mine := list["bulk-0010"]; !mine.SharedBy || mine.SharedWith || !mine.CanManage {
		t.Fatalf("shared-by-me entry = %+v", mine)
	}
	if mine := list["bulk-0011"]; mine.SharedBy || mine.SharedWith {
		t.Fatalf("unshared entry = %+v", mine)
	}
}

func TestConnectionTestReportsAnUntrustedIdentityWithItsChallenge(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	res := decodeTest(t, h.do(t, http.MethodPost, "/api/connections/test", "op",
		strings.NewReader(`{"protocol":"dialer","transport":"direct","config":{"host":"untrusted","password":"s3cret"}}`)))
	if res.OK || res.Cause != "untrusted" || res.Trust == nil || res.Trust.Value != "AB:CD" || res.Trust.Field != "cert" {
		t.Fatalf("result = %+v", res)
	}
}

func TestConnectionTestRedactsURLCredentialsInTheAudit(t *testing.T) {
	h := newHarness(t, withDialPlugin)
	res := decodeTest(t, h.do(t, http.MethodPost, "/api/connections/test", "op",
		strings.NewReader(`{"protocol":"dialer","transport":"direct","config":{"host":"http://leakuser:LeakPass99@127.0.0.1:1/dav/","password":"s3cret"}}`)))
	if res.OK || strings.Contains(res.Message, "LeakPass99") {
		t.Fatalf("result = %+v, want a failure without the URL password", res)
	}
	rows, err := h.store.Audit.List(context.Background(), store.AuditFilter{Event: "connection.test"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("audit rows = %d (%v)", len(rows), err)
	}
	if rows[0].Error == "" || strings.Contains(rows[0].Error, "LeakPass99") {
		t.Fatalf("audit error = %q, want the failure without the URL password", rows[0].Error)
	}
	host := rows[0].Params["host"]
	if strings.Contains(host, "LeakPass99") || !strings.Contains(host, "127.0.0.1:1") {
		t.Fatalf("audit host = %q", host)
	}
}
