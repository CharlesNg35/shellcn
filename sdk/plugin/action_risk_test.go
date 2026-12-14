package plugin_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func withStartRisk(risk plugin.RiskLevel) (plugin.Manifest, []plugin.Route) {
	m, routes := sampleManifest()
	m.Actions[0].Risk = risk
	return m, routes
}

func TestActionRiskOnlyRaisesItsRoute(t *testing.T) {
	for _, risk := range []plugin.RiskLevel{"", plugin.RiskWrite, plugin.RiskDestructive, plugin.RiskPrivileged} {
		m, routes := withStartRisk(risk)
		if err := plugin.Validate(m, routes); err != nil {
			t.Errorf("risk %q over a write route: %v", risk, err)
		}
	}
	for risk, want := range map[plugin.RiskLevel]string{
		plugin.RiskSafe: `action "sample.start" risk "safe" is below its route's "write"`,
		"extreme":       `action "sample.start" has invalid risk "extreme"`,
	} {
		m, routes := withStartRisk(risk)
		if err := plugin.Validate(m, routes); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("risk %q: %v, want %q", risk, err, want)
		}
	}
}

func TestProjectionUsesTheHigherRisk(t *testing.T) {
	for risk, want := range map[plugin.RiskLevel]plugin.RiskLevel{
		"":                     plugin.RiskWrite,
		plugin.RiskWrite:       plugin.RiskWrite,
		plugin.RiskDestructive: plugin.RiskDestructive,
		plugin.RiskPrivileged:  plugin.RiskPrivileged,
	} {
		m, routes := withStartRisk(risk)
		proj := plugin.BuildProjection(m, routeMap(routes))
		if got := proj.Actions[0].Risk; got != want {
			t.Errorf("action risk %q projects %q, want %q", risk, got, want)
		}
	}
	m, routes := withStartRisk(plugin.RiskPrivileged)
	pa := plugin.BuildProjection(m, routeMap(routes)).Actions[0]
	if !plugin.NeedsTypedConfirm(pa, nil) {
		t.Error("a privileged action over a write route must ask for the typed phrase")
	}
}

func TestRiskRank(t *testing.T) {
	order := []plugin.RiskLevel{plugin.RiskSafe, plugin.RiskWrite, plugin.RiskDestructive, plugin.RiskPrivileged}
	for i, r := range order {
		if r.Rank() != i+1 {
			t.Errorf("%s ranks %d", r, r.Rank())
		}
	}
	if plugin.RiskLevel("root").Rank() != 0 {
		t.Error("an unknown level must rank 0")
	}
}

func TestProjectionListsPrivilegedWrites(t *testing.T) {
	m, routes := sampleManifest()
	noop := func(*plugin.RequestContext) (any, error) { return nil, nil }
	routes = append(routes,
		plugin.Route{ID: "sample.config.save", Method: plugin.MethodPut, Path: "/config", Permission: "sample.admin", Risk: plugin.RiskPrivileged, AuditEvent: "sample.config.save", Handle: noop},
		plugin.Route{ID: "sample.config.read", Method: plugin.MethodGet, Path: "/config", Permission: "sample.admin", Risk: plugin.RiskPrivileged, AuditEvent: "sample.config.read", Handle: noop},
	)
	got := plugin.BuildProjection(m, routeMap(routes)).PrivilegedRoutes
	if len(got) != 1 || got[0] != "sample.config.save" {
		t.Fatalf("PrivilegedRoutes = %v; want only the privileged write (not reads, not the shell stream)", got)
	}
}

func TestProjectionListsCriticalWrites(t *testing.T) {
	m, routes := sampleManifest()
	noop := func(*plugin.RequestContext) (any, error) { return nil, nil }
	routes = append(routes,
		plugin.Route{ID: "sample.stack.apply", Method: plugin.MethodPut, Path: "/stacks/{name}", Permission: "sample.admin", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "sample.stack.apply", Handle: noop},
		plugin.Route{ID: "sample.stack.edit", Method: plugin.MethodPut, Path: "/stacks/{name}/draft", Permission: "sample.admin", Risk: plugin.RiskWrite, AuditEvent: "sample.stack.edit", Handle: noop},
	)
	got := plugin.BuildProjection(m, routeMap(routes)).CriticalRoutes
	if !slices.Contains(got, "sample.stack.apply") || slices.Contains(got, "sample.stack.edit") {
		t.Fatalf("CriticalRoutes = %v; want the critical write and not the plain one", got)
	}
}

func TestProjectionCarriesARoutesReversibleOntoItsActions(t *testing.T) {
	m, routes := sampleManifest()
	noop := func(*plugin.RequestContext) (any, error) { return nil, nil }
	routes = append(routes,
		plugin.Route{ID: "sample.release.rollback", Method: plugin.MethodPost, Path: "/releases/{name}/rollback", Permission: "sample.admin", Risk: plugin.RiskDestructive, Critical: true, Reversible: true, AuditEvent: "sample.release.rollback", Handle: noop},
		plugin.Route{ID: "sample.release.delete", Method: plugin.MethodDelete, Path: "/releases/{name}", Permission: "sample.admin", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "sample.release.delete", Handle: noop},
	)
	m.Actions = append(m.Actions,
		plugin.Action{ID: "act.rollback", Label: "Roll back", RouteID: "sample.release.rollback", Confirm: true},
		plugin.Action{ID: "act.delete", Label: "Delete", RouteID: "sample.release.delete", Confirm: true},
	)
	got := map[string]bool{}
	for _, a := range plugin.BuildProjection(m, routeMap(routes)).Actions {
		got[a.ID] = a.Reversible
	}
	if !got["act.rollback"] || got["act.delete"] {
		t.Fatalf("reversible by action = %v; want only the rollback", got)
	}
}
