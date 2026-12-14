package plugin_test

import (
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestValidateColumnSizingHints(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	routes := []plugin.Route{{ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop}}
	manifest := func(col plugin.Column) plugin.Manifest {
		return plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
			Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
			Tabs: []plugin.Panel{{Key: "list", Label: "List", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TableConfig{Compact: true, Columns: []plugin.Column{col}}}},
		}
	}
	ok := plugin.Column{Key: "image", Label: "Image", Width: "18rem", MinWidth: "8rem", MaxWidth: "320px", Priority: plugin.ColumnPriorityLow, Truncate: plugin.TruncateMiddle}
	okBool := plugin.Column{Key: "on", Label: "On", Type: plugin.ColumnBool, BoolLabels: []string{"On", "Off"}}
	if err := plugin.Validate(manifest(okBool), routes); err != nil {
		t.Fatalf("valid bool labels rejected: %v", err)
	}
	if err := plugin.Validate(manifest(ok), routes); err != nil {
		t.Fatalf("valid hints rejected: %v", err)
	}
	for want, col := range map[string]plugin.Column{
		"must be a rem or px length":     {Key: "a", MinWidth: "10%"},
		"minWidth is wider":              {Key: "a", MinWidth: "30rem", MaxWidth: "100px"},
		"boolLabels needs a bool column": {Key: "a", BoolLabels: []string{"On", "Off"}},
		"two non-empty labels":           {Key: "a", Type: plugin.ColumnBool, BoolLabels: []string{"On"}},
		"labels (true, false)":           {Key: "a", Type: plugin.ColumnBool, BoolLabels: []string{"On", " "}},
		"invalid priority":               {Key: "a", Priority: "urgent"},
		"invalid truncate":               {Key: "a", Truncate: "start"},
		"width \"auto\" must be a rem":   {Key: "a", Width: "auto"},
	} {
		err := plugin.Validate(manifest(col), routes)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: err = %v, want %q", col, err, want)
		}
	}
}

func TestValidateResourceColumnBoolLabels(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	routes := []plugin.Route{{ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop}}
	m := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Resources: []plugin.ResourceType{{
			Kind: "thing", List: plugin.DataSource{RouteID: "x.list"},
			Columns: []plugin.Column{{Key: "on", Label: "On", Type: plugin.ColumnBool, BoolLabels: []string{"On"}}},
		}},
	}
	if err := plugin.Validate(m, routes); err == nil || !strings.Contains(err.Error(), `resource "thing" column "on" boolLabels`) {
		t.Fatalf("err = %v", err)
	}
}
