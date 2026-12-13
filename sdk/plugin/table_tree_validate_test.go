package plugin_test

import (
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestValidateTableTree(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	routes := []plugin.Route{{ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop}}
	toggle := plugin.TableControl{Param: "tree", Label: "Tree view", On: "1"}
	manifest := func(tree plugin.TableTree) plugin.Manifest {
		return plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
			Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
			Tabs: []plugin.Panel{{Key: "list", Label: "List", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TableConfig{Controls: []plugin.TableControl{toggle}, Tree: &tree}}},
		}
	}
	if err := plugin.Validate(manifest(plugin.TableTree{IDKey: "pid", HasChildrenKey: "hasChildren", WhenParam: "tree"}), routes); err != nil {
		t.Fatalf("valid tree rejected: %v", err)
	}
	for want, tree := range map[string]plugin.TableTree{
		"must declare idKey":                  {WhenParam: "tree"},
		"must be one of the table's controls": {IDKey: "pid", WhenParam: "flat"},
		"must differ from whenParam":          {IDKey: "pid", WhenParam: "tree", ParentParam: "tree"},
		"collides with a control's param":     {IDKey: "pid", ParentParam: "tree"},
	} {
		if err := plugin.Validate(manifest(tree), routes); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: err = %v, want %q", tree, err, want)
		}
	}
}
