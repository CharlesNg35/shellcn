package plugin_test

import (
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestCriticalAllowedOnDestructiveAndPrivilegedRoutes(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	gid := &plugin.Schema{Groups: []plugin.Group{{Name: "x", Fields: []plugin.Field{{Key: "all", Label: "All", Type: plugin.FieldToggle}}}}}
	all := &plugin.Condition{AllOf: []plugin.Rule{{Field: "all", Op: plugin.OpEq, Value: true}}}
	for _, risk := range []plugin.RiskLevel{plugin.RiskDestructive, plugin.RiskPrivileged} {
		m := plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
			Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		}
		routes := []plugin.Route{
			{ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop},
			{ID: "x.commit", Method: plugin.MethodPost, Path: "/prepared/{gid}/commit", Permission: "x.admin", Risk: risk, Critical: true, Handle: noop},
			{ID: "x.purge", Method: plugin.MethodPost, Path: "/purge/{name}", Permission: "x.admin", Risk: risk, Input: gid, CriticalWhen: all, Handle: noop},
		}
		if err := plugin.Validate(m, routes); err != nil {
			t.Fatalf("%s: critical routes rejected: %v", risk, err)
		}
		need, err := routes[1].ConfirmationFor(plugin.ConfirmRequest{Params: map[string]string{"gid": "tx-7"}})
		if err != nil || !need.Required || need.Expected != "tx-7" {
			t.Fatalf("%s: confirmation = %+v, %v; want the gid typed", risk, need, err)
		}
		need, err = routes[2].ConfirmationFor(plugin.ConfirmRequest{Params: map[string]string{"name": "n"}, Input: map[string]any{"all": true}})
		if err != nil || !need.Required {
			t.Fatalf("%s: criticalWhen confirmation = %+v, %v", risk, need, err)
		}
		if need, _ := routes[2].ConfirmationFor(plugin.ConfirmRequest{Params: map[string]string{"name": "n"}, Input: map[string]any{"all": false}}); need.Required {
			t.Fatalf("%s: criticalWhen held a request that does not match", risk)
		}
	}
}
