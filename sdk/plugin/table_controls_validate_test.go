package plugin_test

import (
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestValidateTableControls(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	routes := []plugin.Route{{ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop}}
	manifest := func(controls ...plugin.TableControl) plugin.Manifest {
		return plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
			Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
			Tabs: []plugin.Panel{{Key: "list", Label: "List", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TableConfig{RefreshIntervalMs: 5000, Controls: controls}}},
		}
	}
	active := plugin.TableControl{Param: "state", Label: "Active only", On: "active", Default: "active"}
	kind := plugin.TableControl{Param: "kind", Label: "Kind", Type: plugin.TableControlSelect, Options: []plugin.FilterOption{{Value: "", Label: "All"}, {Value: "user", Label: "User"}}}
	if err := plugin.Validate(manifest(active, kind), routes); err != nil {
		t.Fatalf("valid controls rejected: %v", err)
	}
	for want, ctrl := range map[string]plugin.TableControl{
		"empty param":               {Label: "A", On: "1"},
		"needs a label":             {Param: "a", On: "1"},
		"must declare on":           {Param: "a", Label: "A"},
		"default must be empty":     {Param: "a", Label: "A", On: "1", Default: "2"},
		"toggle cannot declare":     {Param: "a", Label: "A", On: "1", Options: kind.Options},
		"select must declare":       {Param: "a", Label: "A", Type: plugin.TableControlSelect},
		"is not one of its options": {Param: "a", Label: "A", Type: plugin.TableControlSelect, Options: kind.Options, Default: "x"},
		"invalid type":              {Param: "a", Label: "A", Type: "slider"},
	} {
		err := plugin.Validate(manifest(ctrl), routes)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: err = %v, want %q", ctrl, err, want)
		}
	}
	if err := plugin.Validate(manifest(active, active), routes); err == nil || !strings.Contains(err.Error(), "repeats param") {
		t.Errorf("duplicate param: err = %v", err)
	}
}
