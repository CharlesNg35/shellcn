package mysql

import (
	"context"
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestActivityIsReachableFromTheTree(t *testing.T) {
	for _, g := range New().Manifest().Tree {
		if g.Key == "activity" {
			if g.Ref == nil || g.Ref.Kind != activityKind {
				t.Fatalf("activity group should open the activity view: %#v", g)
			}
			return
		}
	}
	t.Fatal("no Server activity tree group")
}

func TestKillRoutesCarryRiskAndAudit(t *testing.T) {
	routes := map[string]plugin.Route{}
	for _, r := range New().Routes() {
		routes[r.ID] = r
	}
	for id, risk := range map[string]plugin.RiskLevel{
		"mysql.thread.kill_query":      plugin.RiskDestructive,
		"mysql.thread.kill_connection": plugin.RiskPrivileged,
	} {
		r, ok := routes[id]
		if !ok || r.Risk != risk || r.Permission != "mysql.activity.kill" || r.AuditEvent != id || r.Method != plugin.MethodPost {
			t.Fatalf("route %s = %+v, want POST %s with kill permission and audit", id, r, risk)
		}
	}
	for _, id := range []string{"mysql.activity.processlist", "mysql.activity.lockwaits", "mysql.activity.summary", "mysql.user.grants"} {
		if r, ok := routes[id]; !ok || r.Risk != plugin.RiskSafe {
			t.Fatalf("read route %s = %+v, want a safe route", id, r)
		}
	}
}

func TestKillActionsConfirmAndHideWhenNotKillable(t *testing.T) {
	actions := map[string]plugin.Action{}
	for _, a := range New().Manifest().Actions {
		actions[a.ID] = a
	}
	for _, id := range threadActionIDs() {
		a, ok := actions[id]
		if !ok || !a.Confirm || a.ConfirmText == "" {
			t.Fatalf("action %s must exist and confirm: %+v", id, a)
		}
		if a.VisibleWhen == nil || len(a.VisibleWhen.AllOf) != 1 || a.VisibleWhen.AllOf[0].Field != "canKill" {
			t.Fatalf("action %s must be gated on canKill: %+v", id, a.VisibleWhen)
		}
		// Killing the connection ends it, so its own detail returns to the list;
		// a table inside a tab never navigates. Killing the query leaves it.
		want := plugin.NavigateTarget("")
		if id == "mysql.thread.kill_connection" {
			want = plugin.NavigateList
		}
		got := plugin.NavigateTarget("")
		if a.OnSuccess != nil {
			got = a.OnSuccess.Navigate
		}
		if got != want {
			t.Fatalf("action %s navigates to %q, want %q", id, got, want)
		}
	}
}

func TestUserDetailShowsGrants(t *testing.T) {
	for _, r := range New().Manifest().Resources {
		if r.Kind != "user" {
			continue
		}
		for _, tab := range r.Detail.Tabs {
			if tab.Key == "grants" && tab.Source != nil && tab.Source.RouteID == "mysql.user.grants" {
				return
			}
		}
	}
	t.Fatal("user detail has no Grants tab")
}

func TestKillIsRefusedInReadOnlyMode(t *testing.T) {
	s := &Session{opts: options{ReadOnly: true}}
	for name, handle := range map[string]plugin.Handler{"kill query": killQuery, "kill connection": killConnection} {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, s, map[string]string{"id": "42"}, nil, nil)
		if _, err := handle(rc); !errors.Is(err, plugin.ErrForbidden) {
			t.Fatalf("%s in read-only mode = %v, want forbidden", name, err)
		}
	}
}

func TestThreadParamRejectsAnythingButAPositiveInteger(t *testing.T) {
	for _, raw := range []string{"", "0", "-1", "1; KILL 2", "abc"} {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, nil, map[string]string{"id": raw}, nil, nil)
		if _, err := threadParam(rc); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("id %q = %v, want invalid input", raw, err)
		}
	}
}

func TestProcessFilterOnlyKnowsActive(t *testing.T) {
	if where, err := processFilter("active"); err != nil || where == "" {
		t.Fatalf("active filter = %q, %v", where, err)
	}
	if _, err := processFilter("x' OR 1=1"); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("unknown filter should be rejected, got %v", err)
	}
}

func TestAnnotateThreadsGatesKills(t *testing.T) {
	rows := func() []plugin.TableRow {
		return []plugin.TableRow{
			{"id": int64(5), "user": "app", "command": "Query", "own": int64(0)},
			{"id": int64(6), "user": "app", "command": "Sleep", "own": int64(0)},
			{"id": int64(7), "user": "root", "command": "Query", "own": int64(1)},
			{"id": int64(8), "user": "event_scheduler", "command": "Daemon", "own": int64(0)},
			{"id": int64(9), "user": "system user", "command": "Connect", "own": int64(0)},
		}
	}
	got := rows()
	annotateThreads(got, false)
	want := map[int64]bool{5: true, 6: true, 7: false, 8: false, 9: false}
	for _, r := range got {
		id := intValue(r["id"])
		if r["canKill"] != want[id] {
			t.Fatalf("thread %d canKill = %v, want %v", id, r["canKill"], want[id])
		}
		if ref, ok := r[plugin.RowRef].(plugin.ResourceIdentity); !ok || ref.Kind != threadKind || r["_id"] != ref.UID {
			t.Fatalf("thread %d should navigate to its detail: %#v", id, r)
		}
		if _, leaked := r["own"]; leaked {
			t.Fatalf("thread %d leaks the internal own flag", id)
		}
	}
	readOnly := rows()
	annotateThreads(readOnly, true)
	for _, r := range readOnly {
		if r["canKill"] != false {
			t.Fatalf("read-only mode must hide kills: %#v", r)
		}
	}
}
