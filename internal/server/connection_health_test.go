package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/pluginregistry"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// testerV1 is the harness "tester" plugin after a version bump.
type testerV1 struct{ testPlugin }

func (testerV1) Manifest() plugin.Manifest {
	m := testPlugin{}.Manifest()
	m.Version = "1"
	return m
}

func listedHealth(t *testing.T, h *harness, user, id string) string {
	t.Helper()
	resp := h.do(t, http.MethodGet, "/api/connections", user, nil)
	var rows []struct {
		ID     string `json:"id"`
		Health string `json:"health"`
	}
	if err := json.Unmarshal(resp.Body, &rows); err != nil {
		t.Fatalf("list: %d %s", resp.Status, resp.Body)
	}
	for _, r := range rows {
		if r.ID == id {
			return r.Health
		}
	}
	t.Fatalf("connection %s not listed", id)
	return ""
}

func setHealth(t *testing.T, h *harness, user, id, health, pluginID string) {
	t.Helper()
	rec := store.HealthRecord{Health: health, Plugin: pluginID, At: time.Now(), SessionStart: time.Now()}
	if health == "error" {
		rec.Cause = "refused"
	}
	if _, err := h.store.ConnectionPlacements.SetHealth(context.Background(), user, id, rec); err != nil {
		t.Fatal(err)
	}
}

// A newer plugin version may refuse a config an older one accepted, so its
// "ok" is hidden until a session records a new one. An error stays.
func TestConnectionHealthOKFromAnotherPluginVersionIsHidden(t *testing.T) {
	var reg *pluginregistry.Registry
	h := newHarness(t, func(d *server.Deps) { reg = d.Plugins })

	setHealth(t, h, "op", "c-op", "ok", "tester@0")
	setHealth(t, h, "op", "c-boom", "error", "boom@old")
	first := h.do(t, http.MethodGet, "/api/connections", "op", nil)
	if got := listedHealth(t, h, "op", "c-op"); got != "ok" {
		t.Fatalf("ok recorded by this plugin version listed as %q", got)
	}
	if got := listedHealth(t, h, "op", "c-boom"); got != "error" {
		t.Fatalf("error recorded by another plugin version listed as %q, want error", got)
	}

	if err := reg.Replace(testerV1{}); err != nil {
		t.Fatal(err)
	}
	if again := h.conditionalGet(t, "/api/connections", "op", first.Header.Get("ETag")); again.Status != http.StatusOK {
		t.Fatalf("a plugin version bump must change the catalog ETag: got %d", again.Status)
	}
	if got := listedHealth(t, h, "op", "c-op"); got != "" {
		t.Fatalf("ok recorded by tester@0 listed under tester@1 as %q", got)
	}
}

func TestEditingAConnectionTargetClearsEveryUsersHealth(t *testing.T) {
	h := newHarness(t)
	put := func(body string) {
		t.Helper()
		if resp := h.do(t, http.MethodPut, "/api/connections/c-op", "op", strings.NewReader(body)); resp.Status != http.StatusOK {
			t.Fatalf("update: %d %s", resp.Status, resp.Body)
		}
	}
	viewerHealth := func() string {
		placements, _ := h.store.ConnectionPlacements.ListByUser(context.Background(), "viewer")
		for _, p := range placements {
			if p.ConnectionID == "c-op" {
				return p.Health
			}
		}
		return ""
	}
	put(`{"name":"op","transport":"direct","config":{"host":"one"}}`)
	for _, user := range []string{"op", "viewer"} {
		setHealth(t, h, user, "c-op", "error", "tester@0")
	}

	put(`{"name":"renamed","transport":"direct","config":{"host":"one"},"environment":"prod"}`)
	if got := listedHealth(t, h, "op", "c-op"); got != "error" || viewerHealth() != "error" {
		t.Fatalf("a rename or environment change cleared health: owner %q, viewer %q", got, viewerHealth())
	}

	put(`{"name":"renamed","transport":"direct","config":{"host":"other"}}`)
	if got := listedHealth(t, h, "op", "c-op"); got != "" || viewerHealth() != "" {
		t.Fatalf("a target change kept health: owner %q, viewer %q", got, viewerHealth())
	}

	stale := store.HealthRecord{Health: "ok", Plugin: "tester@0", At: time.Now(), SessionStart: time.Now().Add(-time.Minute)}
	if written, err := h.store.ConnectionPlacements.SetHealth(context.Background(), "op", "c-op", stale); err != nil || written {
		t.Fatalf("a session opened before the edit recorded its health: %v %v", written, err)
	}
}

// A keepalive that read the connection before a target edit committed must
// not leave a session dialed with the replaced target, nor record its outcome:
// it retries with the saved settings.
func TestAKeepaliveAcrossATargetEditDialsTheNewTarget(t *testing.T) {
	gate := &gatedProtocolSettings{entered: make(chan struct{}), release: make(chan struct{})}
	h := newHarness(t, func(d *server.Deps) {
		gate.ProtocolSettingStore = d.Store.ProtocolSettings
		d.Protocols = service.NewProtocolService(gate)
	})
	putConnection(t, h, "c-op", `{"name":"op","transport":"direct","config":{"host":"old.local"}}`)
	t.Cleanup(func() { dialedHosts.Delete("c-op") })

	gate.armed.Store(true)
	done := make(chan apiResp, 1)
	go func() { done <- h.do(t, http.MethodPost, "/api/connections/c-op/session", "op", nil) }()
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the keepalive never reached its session acquire")
	}
	putConnection(t, h, "c-op", `{"name":"op","transport":"direct","config":{"host":"new.local"}}`)
	close(gate.release)

	resp := <-done
	if resp.Status != http.StatusOK || !strings.Contains(string(resp.Body), `"state":"connected"`) {
		t.Fatalf("keepalive: %d %s", resp.Status, resp.Body)
	}
	if host, _ := dialedHosts.Load("c-op"); host != "new.local" {
		t.Fatalf("the session left serving dialed %v, want the saved target new.local", host)
	}
	if got := listedHealth(t, h, "op", "c-op"); got != "ok" {
		t.Fatalf("health after the retried keepalive = %q, want ok from the new target", got)
	}
}
