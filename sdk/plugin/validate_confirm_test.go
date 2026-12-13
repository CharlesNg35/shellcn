package plugin_test

import (
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestConfirmTemplatesAndCriticalWhenValidate(t *testing.T) {
	noop := func(*plugin.RequestContext) (any, error) { return nil, nil }
	input := &plugin.Schema{Groups: []plugin.Group{{Name: "Filter", Fields: []plugin.Field{
		{Key: "selector", Label: "Selector", Type: plugin.FieldText},
		{Key: "all", Label: "Everything", Type: plugin.FieldToggle},
		{Key: "pool", Label: "Pool", Type: plugin.FieldAutocomplete, OptionsSource: &plugin.DataSource{RouteID: "x.purge"}},
	}}}}
	m := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Actions: []plugin.Action{
			{ID: "purge", Label: "Purge", RouteID: "x.purge", Confirm: true, Target: "${panel.name}", ConfirmPhrase: "${input.selector}", ConfirmText: "Purge ${input.selector} from ${connection.name}?"},
			{ID: "flush", Label: "Flush", RouteID: "x.purge", Confirm: true, Target: "${option.pool}", ConfirmPhrase: "flush_all"},
		},
	}
	routes := []plugin.Route{{
		ID: "x.purge", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskDestructive,
		Input: input, Handle: noop, ConfirmTarget: plugin.ConfirmConnection,
		CriticalWhen: &plugin.Condition{AnyOf: []plugin.Rule{{Field: "all", Op: plugin.OpEq, Value: true}, {Field: "selector", Op: plugin.OpEmpty}}},
	}}
	if err := plugin.Validate(m, routes); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	proj := plugin.BuildProjection(m, map[string]plugin.Route{"x.purge": routes[0]})
	var purge plugin.ProjectedAction
	for _, a := range proj.Actions {
		if a.ID == "purge" {
			purge = a
		}
	}
	if purge.CriticalWhen == nil {
		t.Fatal("criticalWhen is not projected")
	}
	if plugin.NeedsTypedConfirm(purge, map[string]any{"selector": "app=web"}) {
		t.Fatal("a scoped purge must not be critical")
	}
	if !plugin.NeedsTypedConfirm(purge, map[string]any{"all": true}) {
		t.Fatal("purging everything must be critical")
	}
	if !routes[0].IsCritical(map[string]any{"selector": ""}) {
		t.Fatal("an empty selector purges everything and must be critical")
	}
}
