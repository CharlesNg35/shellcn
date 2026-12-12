package plugin_test

import (
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestValidateCodeEditorOriginalKey(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	routes := []plugin.Route{
		{ID: "x.get", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop},
		{ID: "x.save", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, Handle: noop},
	}
	manifest := func(cfg plugin.CodeEditorConfig) plugin.Manifest {
		cfg.SaveRouteID = "x.save"
		return plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
			Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
			Tabs: []plugin.Panel{{Key: "editor", Label: "Editor", Type: plugin.PanelCodeEditor, Source: &plugin.DataSource{RouteID: "x.get"}, Config: cfg}},
		}
	}
	if err := plugin.Validate(manifest(plugin.CodeEditorConfig{OriginalKey: "original"}), routes); err != nil {
		t.Fatalf("valid originalKey rejected: %v", err)
	}
	for name, cfg := range map[string]plugin.CodeEditorConfig{
		"default content key": {OriginalKey: "content"},
		"save body key":       {OriginalKey: "doc", SaveBodyKey: "doc"},
		"force":               {OriginalKey: "force"},
		"dry run key":         {OriginalKey: "dryRun", DryRunKey: "dryRun"},
	} {
		err := plugin.Validate(manifest(cfg), routes)
		if err == nil || !strings.Contains(err.Error(), "originalKey") {
			t.Errorf("%s: err = %v, want an originalKey collision", name, err)
		}
	}
}
