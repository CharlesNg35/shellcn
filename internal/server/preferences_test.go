package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/store"
)

type prefResp struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

func putPref(t *testing.T, h *harness, user, key, body string) apiResp {
	t.Helper()
	return h.do(t, http.MethodPut, "/api/me/preferences/"+key, user, strings.NewReader(body))
}

func prefAudit(t *testing.T, h *harness, event string) []models.AuditEntry {
	t.Helper()
	rows, err := h.store.Audit.List(context.Background(), store.AuditFilter{Event: event})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func onlyKey(rows []models.AuditEntry, key string) []models.AuditEntry {
	var out []models.AuditEntry
	for _, r := range rows {
		if r.Params["key"] == key {
			out = append(out, r)
		}
	}
	return out
}

func TestPreferencesRoundTripPerUser(t *testing.T) {
	h := newHarness(t)
	key := "dashboard.c-op.main"
	if resp := putPref(t, h, "op", key, `{"value": {"order": ["cpu", "mem"], "span": {"cpu": 2}}}`); resp.Status != http.StatusOK {
		t.Fatalf("put: %d %s", resp.Status, resp.Body)
	}

	resp := h.do(t, http.MethodGet, "/api/me/preferences/"+key, "op", nil)
	var got prefResp
	if resp.Status != http.StatusOK || json.Unmarshal(resp.Body, &got) != nil {
		t.Fatalf("get: %d %s", resp.Status, resp.Body)
	}
	if got.Key != key || string(got.Value) != `{"order":["cpu","mem"],"span":{"cpu":2}}` {
		t.Fatalf("stored value = %+v", got)
	}

	if resp := h.do(t, http.MethodGet, "/api/me/preferences/"+key, "op2", nil); resp.Status != http.StatusNotFound {
		t.Fatalf("another user read op's preference: %d %s", resp.Status, resp.Body)
	}
	if resp := h.do(t, http.MethodGet, "/api/me/preferences/"+key, "admin", nil); resp.Status != http.StatusNotFound {
		t.Fatalf("an admin read op's preference: %d %s", resp.Status, resp.Body)
	}
	if resp := h.do(t, http.MethodDelete, "/api/me/preferences/"+key, "op2", nil); resp.Status != http.StatusNoContent {
		t.Fatalf("delete of a key op2 lacks: %d", resp.Status)
	}
	if resp := h.do(t, http.MethodGet, "/api/me/preferences/"+key, "op", nil); resp.Status != http.StatusOK {
		t.Fatalf("op2's delete removed op's preference: %d", resp.Status)
	}

	putPref(t, h, "op", "desktop.display", `{"value": {"scale": "fit"}}`)
	putPref(t, h, "op", "dashboard.c-op.detail", `{"value": []}`)
	resp = h.do(t, http.MethodGet, "/api/me/preferences?prefix=dashboard.c-op.", "op", nil)
	var list struct {
		Items []prefResp `json:"items"`
	}
	if resp.Status != http.StatusOK || json.Unmarshal(resp.Body, &list) != nil {
		t.Fatalf("list: %d %s", resp.Status, resp.Body)
	}
	if len(list.Items) != 2 || list.Items[0].Key != "dashboard.c-op.detail" || list.Items[1].Key != key {
		t.Fatalf("prefix list = %+v", list.Items)
	}

	if resp := h.do(t, http.MethodDelete, "/api/me/preferences/"+key, "op", nil); resp.Status != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.Status)
	}
	if resp := h.do(t, http.MethodGet, "/api/me/preferences/"+key, "op", nil); resp.Status != http.StatusNotFound {
		t.Fatalf("after delete: %d", resp.Status)
	}
}

func TestPreferencesAuditOnlyRealChanges(t *testing.T) {
	h := newHarness(t)
	key := "dashboard.c-op.main"
	for range 3 {
		if resp := putPref(t, h, "op", key, `{"value": {"order": ["cpu"]}}`); resp.Status != http.StatusOK {
			t.Fatalf("put: %d %s", resp.Status, resp.Body)
		}
	}
	putPref(t, h, "op", key, `{"value":{ "order" : [ "cpu" ] }}`)
	putPref(t, h, "op", "layout.sizes", `{"value": {"a": 1, "b": 2.0}}`)
	putPref(t, h, "op", "layout.sizes", `{"value": {"b": 2, "a": 1.0}}`)
	if rows := prefAudit(t, h, "preference.update"); len(rows) != 2 {
		t.Fatalf("reordered keys and 1 vs 1.0 must be the same value: %d rows", len(rows))
	}
	rows := onlyKey(prefAudit(t, h, "preference.update"), key)
	if len(rows) != 1 {
		t.Fatalf("saving the same value again must not audit: %d rows", len(rows))
	}
	if rows[0].Params["key"] != key || rows[0].UserID != "op" || rows[0].Risk != "write" || rows[0].Result != models.AuditAllowed {
		t.Fatalf("audit row = %+v", rows[0])
	}
	for _, v := range rows[0].Params {
		if strings.Contains(v, "cpu") {
			t.Fatalf("the value leaked into the audit row: %+v", rows[0].Params)
		}
	}

	putPref(t, h, "op", key, `{"value": {"order": ["mem", "cpu"]}}`)
	if rows := onlyKey(prefAudit(t, h, "preference.update"), key); len(rows) != 2 {
		t.Fatalf("a real change must audit once: %d rows", len(rows))
	}

	h.do(t, http.MethodDelete, "/api/me/preferences/"+key, "op", nil)
	h.do(t, http.MethodDelete, "/api/me/preferences/"+key, "op", nil)
	if rows := onlyKey(prefAudit(t, h, "preference.delete"), key); len(rows) != 1 {
		t.Fatalf("deleting a missing key must not audit: %d rows", len(rows))
	}
}

func TestPreferencesValidation(t *testing.T) {
	h := newHarness(t)
	for _, key := range []string{
		"Dashboard.x", "1abc", "dash/board", "a..b", "a.b c", "a.b.c.d.e.f.g.h",
		strings.Repeat("a", service.MaxPreferenceKeyLen+1),
	} {
		if resp := putPref(t, h, "op", strings.ReplaceAll(key, " ", "%20"), `{"value": 1}`); resp.Status != http.StatusBadRequest && resp.Status != http.StatusNotFound {
			t.Fatalf("key %q: %d %s", key, resp.Status, resp.Body)
		}
	}
	for _, body := range []string{`{}`, `{"value": }`, `not json`} {
		if resp := putPref(t, h, "op", "ok.key", body); resp.Status != http.StatusBadRequest {
			t.Fatalf("body %q: %d %s", body, resp.Status, resp.Body)
		}
	}
	big := `{"value": "` + strings.Repeat("x", service.MaxPreferenceBytes) + `"}`
	if resp := putPref(t, h, "op", "ok.key", big); resp.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized value: %d %s", resp.Status, resp.Body)
	}
	huge := `{"value": "` + strings.Repeat("x", 4*service.MaxPreferenceBytes) + `"}`
	if resp := putPref(t, h, "op", "ok.key", huge); resp.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: %d %s", resp.Status, resp.Body)
	}
	if resp := h.do(t, http.MethodGet, "/api/me/preferences?prefix=Bad%20prefix", "op", nil); resp.Status != http.StatusBadRequest {
		t.Fatalf("bad prefix: %d %s", resp.Status, resp.Body)
	}
	if rows := prefAudit(t, h, "preference.update"); len(rows) != 0 {
		t.Fatalf("refused writes must not audit: %d rows", len(rows))
	}
}

func TestPreferencesCapPerUser(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for i := range service.MaxPreferencesPerUser {
		p := models.Preference{UserID: "op", Key: fmt.Sprintf("fill.k%d", i), Value: "1"}
		if err := h.store.Preferences.Set(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	if resp := putPref(t, h, "op", "one.more", `{"value": 1}`); resp.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("over the cap: %d %s", resp.Status, resp.Body)
	}
	if resp := putPref(t, h, "op", "fill.k0", `{"value": 2}`); resp.Status != http.StatusOK {
		t.Fatalf("updating an existing key at the cap: %d %s", resp.Status, resp.Body)
	}
	if resp := putPref(t, h, "op2", "one.more", `{"value": 1}`); resp.Status != http.StatusOK {
		t.Fatalf("the cap is per user: %d %s", resp.Status, resp.Body)
	}
}

func TestPreferencesNeedSessionAndCSRF(t *testing.T) {
	h := newHarness(t)
	if resp := h.do(t, http.MethodGet, "/api/me/preferences", "", nil); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous list: %d", resp.Status)
	}
	req, err := http.NewRequest(http.MethodPut, h.ts.URL+"/api/me/preferences/ok.key", strings.NewReader(`{"value": 1}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: h.sessions["op"].ID})
	resp, err := h.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("put without CSRF: %d", resp.StatusCode)
	}
	if _, err := h.store.Preferences.Get(context.Background(), "op", "ok.key"); err == nil {
		t.Fatal("a write without CSRF was stored")
	}
}

func TestConnectionPreferencesFollowAccessAndTheConnection(t *testing.T) {
	h := newHarness(t)
	base := "/api/connections/c-op/preferences/"
	if resp := h.do(t, http.MethodPut, base+"dashboard.main", "op", strings.NewReader(`{"value": {"order": ["cpu"]}}`)); resp.Status != http.StatusOK {
		t.Fatalf("put: %d %s", resp.Status, resp.Body)
	}
	if resp := h.do(t, http.MethodGet, "/api/me/preferences/dashboard.main", "op", nil); resp.Status != http.StatusNotFound {
		t.Fatalf("a connection's key leaked into the user scope: %d %s", resp.Status, resp.Body)
	}
	resp := h.do(t, http.MethodGet, "/api/connections/c-op/preferences?prefix=dashboard.", "op", nil)
	var list struct {
		Items []prefResp `json:"items"`
	}
	if resp.Status != http.StatusOK || json.Unmarshal(resp.Body, &list) != nil || len(list.Items) != 1 || list.Items[0].Key != "dashboard.main" {
		t.Fatalf("connection list: %d %s", resp.Status, resp.Body)
	}
	rows := prefAudit(t, h, "preference.update")
	if len(rows) != 1 || rows[0].ConnectionID != "c-op" {
		t.Fatalf("audit rows = %+v", rows)
	}

	for _, user := range []string{"viewer", "op2"} {
		if resp := h.do(t, http.MethodGet, base+"dashboard.main", user, nil); resp.Status == http.StatusOK {
			t.Fatalf("%s without access to c-op read a preference on it", user)
		}
		if resp := h.do(t, http.MethodPut, base+"dashboard.main", user, strings.NewReader(`{"value": 1}`)); resp.Status == http.StatusOK {
			t.Fatalf("%s without access to c-op wrote a preference on it", user)
		}
	}
	if resp := h.do(t, http.MethodGet, "/api/connections/missing/preferences/dashboard.main", "op", nil); resp.Status != http.StatusNotFound {
		t.Fatalf("missing connection: %d", resp.Status)
	}

	if err := h.store.DeleteConnectionData(context.Background(), "c-op"); err != nil {
		t.Fatal(err)
	}
	if left, _ := h.store.Preferences.List(context.Background(), "op", "c-op", ""); len(left) != 0 {
		t.Fatalf("deleting the connection left %d preferences", len(left))
	}
}

func TestPreferencesCapHoldsUnderConcurrentWrites(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for i := range service.MaxPreferencesPerUser - 5 {
		p := models.Preference{UserID: "op", Key: fmt.Sprintf("fill.k%d", i), Value: "1"}
		if err := h.store.Preferences.Set(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	var accepted atomic.Int64
	for i := range 40 {
		wg.Go(func() {
			if putPref(t, h, "op", fmt.Sprintf("race.k%d", i), `{"value": 1}`).Status == http.StatusOK {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	all, _ := h.store.Preferences.List(ctx, "op", "", "")
	if accepted.Load() != 5 || len(all) != service.MaxPreferencesPerUser {
		t.Fatalf("accepted %d, stored %d; want 5 and %d", accepted.Load(), len(all), service.MaxPreferencesPerUser)
	}
}

func TestConnectionKeysDoNotUseTheUsersOwnCap(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for i := range service.MaxPreferencesPerUser {
		p := models.Preference{UserID: "op", Key: fmt.Sprintf("fill.k%d", i), Value: "1"}
		if err := h.store.Preferences.Set(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	base := "/api/connections/c-op/preferences/"
	if resp := h.do(t, http.MethodPut, base+"dashboard.main", "op", strings.NewReader(`{"value": 1}`)); resp.Status != http.StatusOK {
		t.Fatalf("a connection key with the own keys full: %d %s", resp.Status, resp.Body)
	}
	for i := range service.MaxPreferencesPerConnection - 1 {
		p := models.Preference{UserID: "op", Key: fmt.Sprintf("@c-op/fill.k%d", i), ConnectionID: "c-op", Value: "1"}
		if err := h.store.Preferences.Set(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	if resp := h.do(t, http.MethodPut, base+"dashboard.more", "op", strings.NewReader(`{"value": 1}`)); resp.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("over the connection cap: %d %s", resp.Status, resp.Body)
	}
}

func TestMissingPreferenceSaysSoPlainly(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodGet, "/api/me/preferences/never.saved", "op", nil)
	if resp.Status != http.StatusNotFound || strings.Contains(string(resp.Body), "record") {
		t.Fatalf("missing key: %d %s", resp.Status, resp.Body)
	}
}
