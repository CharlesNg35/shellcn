package postgresql

import (
	"context"
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestActivityIsReachableFromTheTree(t *testing.T) {
	m := New().Manifest()
	groups := map[string]plugin.TreeGroup{}
	for _, g := range m.Tree {
		groups[g.Key] = g
	}
	if g := groups["activity"]; g.Ref == nil || g.Ref.Kind != activityKind {
		t.Fatalf("activity group should open the activity view, got %#v", g)
	}
	if g := groups["roles"]; g.ResourceKind != roleKind {
		t.Fatalf("roles group should open the role list, got %#v", g)
	}
}

func TestSessionSignalRoutesCarryRiskAndAudit(t *testing.T) {
	routes := map[string]plugin.Route{}
	for _, r := range New().Routes() {
		routes[r.ID] = r
	}
	want := map[string]plugin.RiskLevel{
		"postgresql.session.cancel":    plugin.RiskDestructive,
		"postgresql.session.terminate": plugin.RiskPrivileged,
	}
	for id, risk := range want {
		r, ok := routes[id]
		if !ok {
			t.Fatalf("route %s missing", id)
		}
		if r.Risk != risk || r.Permission != "postgresql.activity.signal" || r.AuditEvent != id || r.Method != plugin.MethodPost {
			t.Fatalf("route %s = %+v, want POST %s risk with signal permission and audit", id, r, risk)
		}
	}
	for _, id := range []string{"postgresql.activity.sessions", "postgresql.activity.blocking", "postgresql.activity.summary", "postgresql.roles.list"} {
		if r, ok := routes[id]; !ok || r.Risk != plugin.RiskSafe {
			t.Fatalf("read route %s = %+v, want a safe route", id, r)
		}
	}
}

func TestSessionActionsConfirmAndHideWhenNotSignalable(t *testing.T) {
	actions := map[string]plugin.Action{}
	for _, a := range New().Manifest().Actions {
		actions[a.ID] = a
	}
	for _, id := range sessionActionIDs() {
		a, ok := actions[id]
		if !ok {
			t.Fatalf("action %s missing", id)
		}
		if !a.Confirm || a.ConfirmText == "" {
			t.Fatalf("action %s must confirm: %+v", id, a)
		}
		if a.VisibleWhen == nil || len(a.VisibleWhen.AllOf) != 1 || a.VisibleWhen.AllOf[0].Field != "canSignal" {
			t.Fatalf("action %s must be gated on canSignal: %+v", id, a.VisibleWhen)
		}
		// Terminating ends the session, so its own detail returns to the list; a
		// table inside a tab never navigates. Cancelling leaves the session.
		want := plugin.NavigateTarget("")
		if id == "postgresql.session.terminate" {
			want = plugin.NavigateList
		}
		if got := navigation(a); got != want {
			t.Fatalf("action %s navigates to %q, want %q", id, got, want)
		}
	}
}

func navigation(a plugin.Action) plugin.NavigateTarget {
	if a.OnSuccess == nil {
		return ""
	}
	return a.OnSuccess.Navigate
}

func TestSessionTablesRefreshAndOfferSignals(t *testing.T) {
	var activity plugin.ResourceType
	for _, r := range New().Manifest().Resources {
		if r.Kind == activityKind {
			activity = r
		}
	}
	tabs := map[string]plugin.Panel{}
	for _, tab := range activity.Detail.Tabs {
		tabs[tab.Key] = tab
	}
	for _, key := range []string{"sessions", "blocking"} {
		cfg, ok := tabs[key].Config.(plugin.TableConfig)
		if !ok {
			t.Fatalf("activity tab %q missing or not a table", key)
		}
		if cfg.RefreshIntervalMs <= 0 || len(cfg.RowActionIDs) != 2 {
			t.Fatalf("activity tab %q = %+v, want auto refresh and cancel/terminate", key, cfg)
		}
	}
	controls := tabs["sessions"].Config.(plugin.TableConfig).Controls
	if len(controls) != 1 || controls[0].Param != "state" || controls[0].Default != controls[0].On || controls[0].On != "active" {
		t.Fatalf("sessions should start on active sessions only, behind a toggle: %+v", controls)
	}
}

func TestSignalIsRefusedInReadOnlyMode(t *testing.T) {
	s := &Session{opts: options{ReadOnly: true}}
	for name, handle := range map[string]plugin.Handler{"cancel": cancelSession, "terminate": terminateSession} {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, s, map[string]string{"pid": "42"}, nil, nil)
		if _, err := handle(rc); !errors.Is(err, plugin.ErrForbidden) {
			t.Fatalf("%s in read-only mode = %v, want forbidden", name, err)
		}
	}
}

func TestPidParamRejectsAnythingButAPositiveInteger(t *testing.T) {
	for _, raw := range []string{"", "0", "-1", "1;SELECT 1", "abc", "99999999999"} {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, nil, map[string]string{"pid": raw}, nil, nil)
		if _, err := pidParam(rc); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("pid %q = %v, want invalid input", raw, err)
		}
	}
}

func TestSessionFilterOnlyKnowsActive(t *testing.T) {
	if where, err := sessionFilter("active"); err != nil || where == "" {
		t.Fatalf("active filter = %q, %v", where, err)
	}
	if _, err := sessionFilter("idle'; DROP TABLE x; --"); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("unknown state filter should be rejected, got %v", err)
	}
}

func TestAnnotateSessionsGatesSignalsAndCountsBlockers(t *testing.T) {
	rows := func() []plugin.TableRow {
		return []plugin.TableRow{
			{"pid": int32(10), "backend_type": "client backend", "blocked_by": "", "own": false},
			{"pid": int32(11), "backend_type": "client backend", "blocked_by": "10", "own": false},
			{"pid": int32(12), "backend_type": "client backend", "blocked_by": "10, 11", "own": false},
			{"pid": int32(13), "backend_type": "client backend", "blocked_by": "", "own": true},
			{"pid": int32(14), "backend_type": "checkpointer", "blocked_by": nil, "own": false},
		}
	}
	got := rows()
	annotateSessions(got, false)
	wantSignal := map[int64]bool{10: true, 11: true, 12: true, 13: false, 14: false}
	wantBlocking := map[int64]int{10: 2, 11: 1, 12: 0}
	for _, r := range got {
		pid := intValue(r["pid"])
		if r["canSignal"] != wantSignal[pid] {
			t.Fatalf("pid %d canSignal = %v, want %v", pid, r["canSignal"], wantSignal[pid])
		}
		if want, ok := wantBlocking[pid]; ok && r["blocking"] != want {
			t.Fatalf("pid %d blocking = %v, want %d", pid, r["blocking"], want)
		}
		ref, ok := r[plugin.RowRef].(plugin.ResourceIdentity)
		if !ok || ref.Kind != sessionKind || r["_id"] != ref.UID {
			t.Fatalf("pid %d should navigate to its session: %#v", pid, r)
		}
		if _, leaked := r["own"]; leaked {
			t.Fatalf("pid %d leaks the internal own flag", pid)
		}
	}
	if got[0]["blocked_by"] != nil {
		t.Fatalf("an unblocked session should show no blockers, got %#v", got[0]["blocked_by"])
	}

	readOnly := rows()
	annotateSessions(readOnly, true)
	for _, r := range readOnly {
		if r["canSignal"] != false {
			t.Fatalf("read-only mode must hide signals: %#v", r)
		}
	}
}
