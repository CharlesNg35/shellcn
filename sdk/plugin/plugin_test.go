package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestValidateAcceptsAllLayouts(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	for _, layout := range []plugin.Layout{plugin.LayoutTabs, plugin.LayoutSidebarTree, plugin.LayoutDashboard} {
		m := plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
			Category: plugin.CategoryOther, Layout: layout,
			SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		}
		routes := []plugin.Route{{ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop}}
		if err := plugin.Validate(m, routes); err != nil {
			t.Fatalf("layout %q should be valid: %v", layout, err)
		}
	}
}

func TestValidateCompositeSchemaFields(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	base := func(input *plugin.Schema) ([]plugin.Route, plugin.Manifest) {
		m := plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
			Category: plugin.CategoryOther, Layout: plugin.LayoutTabs,
			SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		}
		routes := []plugin.Route{{ID: "x.create", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, Input: input, Handle: noop}}
		return routes, m
	}

	columns := &plugin.Schema{Groups: []plugin.Group{{Name: "Table", Fields: []plugin.Field{
		{Key: "name", Label: "Name", Type: plugin.FieldText, Required: true},
		{Key: "columns", Label: "Columns", Type: plugin.FieldArray, Item: &plugin.Field{
			Type: plugin.FieldObject, Fields: []plugin.Field{
				{Key: "name", Label: "Name", Type: plugin.FieldText, Required: true},
				{Key: "type", Label: "Type", Type: plugin.FieldSelect, Options: []plugin.Option{{Label: "Int", Value: "INT"}}},
				{Key: "nullable", Label: "Nullable", Type: plugin.FieldToggle},
			},
		}},
	}}}}
	routes, m := base(columns)
	if err := plugin.Validate(m, routes); err != nil {
		t.Fatalf("valid composite schema rejected: %v", err)
	}

	bad := map[string]*plugin.Schema{
		"object without fields": {Groups: []plugin.Group{{Name: "G", Fields: []plugin.Field{{Key: "o", Type: plugin.FieldObject}}}}},
		"array without item":    {Groups: []plugin.Group{{Name: "G", Fields: []plugin.Field{{Key: "a", Type: plugin.FieldArray}}}}},
		"array min over max":    {Groups: []plugin.Group{{Name: "G", Fields: []plugin.Field{{Key: "a", Type: plugin.FieldArray, MinItems: 3, MaxItems: 1, Item: &plugin.Field{Type: plugin.FieldText}}}}}},
	}
	for name, input := range bad {
		routes, m := base(input)
		if err := plugin.Validate(m, routes); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
}

func TestDashboardConfigMapAndPanelValidate(t *testing.T) {
	cfg := plugin.DashboardConfig{Cells: []plugin.Panel{
		{Key: "a", Label: "A", Type: plugin.PanelDocument, Source: &plugin.DataSource{RouteID: "x.overview"}, Span: 2},
		{Key: "b", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}},
	}}
	if len(cfg.Cells) != 2 || cfg.Cells[0].Span != 2 {
		t.Fatalf("DashboardConfig cells = %#v", cfg.Cells)
	}

	// A dashboard-panel tab carries its cells in config and needs no tab source.
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	m := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Tabs:                []plugin.Panel{{Key: "overview", Label: "Overview", Type: plugin.PanelDashboard, Config: cfg}},
	}
	routes := []plugin.Route{
		{ID: "x.overview", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop},
		{ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop},
	}
	if err := plugin.Validate(m, routes); err != nil {
		t.Fatalf("dashboard-panel tab should validate: %v", err)
	}
}

func TestMetricsConfigMap(t *testing.T) {
	full := plugin.MetricsConfig{
		Stats:  []plugin.MetricStat{{Key: "conns", Label: "Connections"}},
		Gauges: []plugin.MetricGauge{{Key: "cpu", Label: "CPU", Unit: "%", Max: 100}},
		Series: []plugin.MetricSeries{{Key: "cpu", Label: "CPU"}},
	}
	if len(full.Stats) == 0 || len(full.Gauges) == 0 || len(full.Series) == 0 {
		t.Fatalf("MetricsConfig = %#v", full)
	}
}

func TestDockActionRequiresPanel(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	routes := []plugin.Route{{ID: "x.logs", Method: plugin.MethodWS, Permission: "x.read", Risk: plugin.RiskSafe, Stream: func(*plugin.RequestContext, plugin.ClientStream) error { return nil }}, {ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop}}
	base := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
	}
	bad := base
	bad.Actions = []plugin.Action{{ID: "a", Label: "Logs", RouteID: "x.logs", Open: plugin.OpenDock}}
	if err := plugin.Validate(bad, routes); err == nil {
		t.Fatal("dock action without a panel should be rejected")
	}
	ok := base
	ok.Actions = []plugin.Action{
		{ID: "a", Label: "Logs", RouteID: "x.logs", Open: plugin.OpenDock, Panel: plugin.PanelLogStream},
		{ID: "b", Label: "Peek", RouteID: "x.logs", Open: plugin.OpenDialog, Panel: plugin.PanelLogStream},
	}
	if err := plugin.Validate(ok, routes); err != nil {
		t.Fatalf("dock/dialog actions with a panel should validate: %v", err)
	}
}

func TestPromptInputActionNeedsPanelAndRouteInput(t *testing.T) {
	stream := func(*plugin.RequestContext, plugin.ClientStream) error { return nil }
	input := &plugin.Schema{Groups: []plugin.Group{{Name: "Image", Fields: []plugin.Field{{Key: "image", Label: "Image", Type: plugin.FieldText, Required: true}}}}}
	routes := []plugin.Route{
		{ID: "x.pull", Method: plugin.MethodWS, Permission: "x.write", Risk: plugin.RiskWrite, Input: input, Stream: stream},
		{ID: "x.tail", Method: plugin.MethodWS, Permission: "x.read", Risk: plugin.RiskSafe, Stream: stream},
	}
	base := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
	}
	cases := map[string]plugin.Action{
		"no panel": {ID: "a", Label: "Pull", RouteID: "x.pull", PromptInput: true},
		"no input": {ID: "a", Label: "Tail", RouteID: "x.tail", Open: plugin.OpenDock, Panel: plugin.PanelLogStream, PromptInput: true},
	}
	for name, a := range cases {
		m := base
		m.Actions = []plugin.Action{a}
		if err := plugin.Validate(m, routes); err == nil {
			t.Errorf("%s: prompt-input action should be rejected", name)
		}
	}
	ok := base
	ok.Actions = []plugin.Action{{ID: "a", Label: "Pull", RouteID: "x.pull", Open: plugin.OpenDock, Panel: plugin.PanelTaskProgress, PromptInput: true}}
	if err := plugin.Validate(ok, routes); err != nil {
		t.Fatalf("prompt-input dock action should validate: %v", err)
	}
}

func TestActionPreviewNeedsASafeListANounAndAConfirm(t *testing.T) {
	noop := func(*plugin.RequestContext) (any, error) { return nil, nil }
	routes := []plugin.Route{
		{ID: "x.prune", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskDestructive, Handle: noop},
		{ID: "x.prunable", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop},
		{ID: "x.prune.form", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskDestructive, Handle: noop, Input: &plugin.Schema{}},
	}
	base := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
	}
	noun := &plugin.Noun{One: "volume", Other: "volumes"}
	preview := func(route string) *plugin.ActionPreview {
		return &plugin.ActionPreview{Source: plugin.DataSource{RouteID: route}, SizeField: "size"}
	}
	cases := map[string]plugin.Action{
		"unsafe list": {ID: "a", Label: "Prune", RouteID: "x.prune", Confirm: true, Noun: noun, Preview: preview("x.prune")},
		"no noun":     {ID: "a", Label: "Prune", RouteID: "x.prune", Confirm: true, Preview: preview("x.prunable")},
		"no confirm":  {ID: "a", Label: "Prune", RouteID: "x.prune", Noun: noun, Preview: preview("x.prunable")},
		"route input": {ID: "a", Label: "Prune", RouteID: "x.prune.form", Confirm: true, Noun: noun, Preview: preview("x.prunable")},
		"GET route":   {ID: "a", Label: "Prune", RouteID: "x.prunable", Confirm: true, Noun: noun, Preview: preview("x.prunable")},
	}
	for name, a := range cases {
		m := base
		m.Actions = []plugin.Action{a}
		err := plugin.Validate(m, routes)
		if err == nil {
			t.Errorf("%s: preview should be rejected", name)
			continue
		}
		if (name == "route input" || name == "GET route") && !strings.Contains(err.Error(), "must be a non-GET with no input") {
			t.Errorf("%s: rejected for the wrong reason: %v", name, err)
		}
	}
	ok := base
	ok.Actions = []plugin.Action{{ID: "a", Label: "Prune", RouteID: "x.prune", Confirm: true, Noun: noun, Preview: preview("x.prunable")}}
	if err := plugin.Validate(ok, routes); err != nil {
		t.Fatalf("preview action should validate: %v", err)
	}
}

func TestValidateRejectsBadManifests(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	base := func() (plugin.Manifest, []plugin.Route) {
		return plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion, Name: "x", Title: "X",
			Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		}, []plugin.Route{
			{ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop},
		}
	}

	tests := []struct {
		name string
		want string
		mut  func(*plugin.Manifest, *[]plugin.Route)
	}{
		{"unsupported api version", "APIVersion", func(m *plugin.Manifest, _ *[]plugin.Route) { m.APIVersion = 99 }},
		{"missing name", "Name is required", func(m *plugin.Manifest, _ *[]plugin.Route) { m.Name = "" }},
		{"name with uppercase", "Name \"Bad\" is invalid", func(m *plugin.Manifest, _ *[]plugin.Route) { m.Name = "Bad" }},
		{"name with dot", "Name \"bad.plugin\" is invalid", func(m *plugin.Manifest, _ *[]plugin.Route) { m.Name = "bad.plugin" }},
		{"name with slash", "Name \"bad/plugin\" is invalid", func(m *plugin.Manifest, _ *[]plugin.Route) { m.Name = "bad/plugin" }},
		{"name with leading digit", "Name \"1bad\" is invalid", func(m *plugin.Manifest, _ *[]plugin.Route) { m.Name = "1bad" }},
		{"critical stream", "cannot be critical: a stream cannot carry", func(_ *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{
				ID: "x.wipe", Method: plugin.MethodWS, Path: "/wipe", Permission: "x.delete", Risk: plugin.RiskDestructive, Critical: true,
				Stream: func(*plugin.RequestContext, plugin.ClientStream) error { return nil },
			})
		}},
		{"missing category", "Category is required", func(m *plugin.Manifest, _ *[]plugin.Route) { m.Category = "" }},
		{"unknown category", "not a built-in category", func(m *plugin.Manifest, _ *[]plugin.Route) { m.Category = "weird" }},
		{"missing transport", "must declare at least one transport", func(m *plugin.Manifest, _ *[]plugin.Route) { m.SupportedTransports = nil }},
		{"unknown transport", "unsupported transport", func(m *plugin.Manifest, _ *[]plugin.Route) { m.SupportedTransports = []plugin.Transport{"wormhole"} }},
		{"agent without profile", "AgentProfile is required", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.SupportedTransports = []plugin.Transport{plugin.TransportDirect, plugin.TransportAgent}
		}},
		{"agent with unknown proxy mode", "proxy mode \"wormhole\" is not supported", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.SupportedTransports = []plugin.Transport{plugin.TransportAgent}
			m.Agent = &plugin.AgentProfile{Proxy: plugin.ProxyTarget{Mode: "wormhole", Address: "127.0.0.1:1"}}
		}},
		{"agent tcp without proxy address", "proxy address is required", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.SupportedTransports = []plugin.Transport{plugin.TransportAgent}
			m.Agent = &plugin.AgentProfile{Proxy: plugin.ProxyTarget{Mode: plugin.AgentTCP}}
		}},
		{"duplicate route id", "duplicate route ID", func(_ *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.list", Method: plugin.MethodGet, Permission: "p", Risk: plugin.RiskSafe, Handle: noop})
		}},
		{"route outside plugin namespace", "must be namespaced under plugin", func(_ *plugin.Manifest, r *[]plugin.Route) {
			(*r)[0].ID = "other.list"
		}},
		{"route missing permission", "missing a Permission", func(_ *plugin.Manifest, r *[]plugin.Route) {
			(*r)[0].Permission = ""
		}},
		{"ws route missing stream", "missing a Stream", func(_ *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.ws", Method: plugin.MethodWS, Permission: "p", Risk: plugin.RiskSafe})
		}},
		{"tab references unknown route", "references unknown route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "t", Label: "T", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "ghost"}}}
		}},
		{"tab source method must match route", "declares method", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "t", Label: "T", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list", Method: plugin.MethodPost}}}
		}},
		{"only a stream source can be synced", "declares Synced", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "t", Label: "T", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list", Synced: true}}}
		}},
		{"query editor source must be stream", "invalid stream method", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "query", Label: "Query", Type: plugin.PanelQueryEditor, Source: &plugin.DataSource{RouteID: "x.list"}}}
		}},
		{"table insert source must be write route", "invalid write method", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "table", Label: "Table", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TableConfig{
				Editable: true,
				Insert:   &plugin.DataSource{RouteID: "x.list"},
			}}}
		}},
		{"object detail section layout must be known", "layout \"grid\" is not list, stats or facts", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "d", Label: "D", Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.ObjectDetailConfig{
				Sections: []plugin.ObjectDetailSection{{Layout: "grid"}},
			}}}
		}},
		{"object detail precision must be bounded", "precision 9 is outside 0..6", func(m *plugin.Manifest, _ *[]plugin.Route) {
			nine := 9
			m.Tabs = []plugin.Panel{{Key: "d", Label: "D", Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.ObjectDetailConfig{
				Sections: []plugin.ObjectDetailSection{{Fields: []plugin.ObjectDetailField{{Key: "n", Precision: &nine}}}},
			}}}
		}},
		{"table inline action must exist", "inlineActionIds references unknown action \"ghost\"", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "table", Label: "Table", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TableConfig{
				InlineActionIDs: []string{"ghost"},
			}}}
		}},
		{"table inline actions are bounded", "inlineActionIds: at most 2", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "x.a", Label: "A", RouteID: "x.list"}}
			m.Tabs = []plugin.Panel{{Key: "table", Label: "Table", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TableConfig{
				InlineActionIDs: []string{"x.a", "x.a", "x.a"},
			}}}
		}},
		{"table watch source must be stream", "invalid stream method", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "table", Label: "Table", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TableConfig{
				Watch: &plugin.DataSource{RouteID: "x.list"},
			}}}
		}},
		{"dashboard cell source must validate", "cell \"logs\" source references route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "overview", Label: "Overview", Type: plugin.PanelDashboard, Config: plugin.DashboardConfig{Cells: []plugin.Panel{{
				Key: "logs", Label: "Logs", Type: plugin.PanelLogStream, Source: &plugin.DataSource{RouteID: "x.list"},
			}}}}}
		}},
		{"file browser config references unknown route", "upload.routeId references unknown route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "files", Label: "Files", Type: plugin.PanelFileBrowser, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.FileBrowserConfig{Upload: plugin.FileUploadConfig{RouteID: "ghost"}}}}
		}},
		{"critical download route", "a download cannot carry the typed confirmation", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.export", Method: plugin.MethodGet, Permission: "x.delete", Risk: plugin.RiskDestructive, Critical: true, Handle: noop})
			m.Tabs = []plugin.Panel{{Key: "files", Label: "Files", Type: plugin.PanelFileBrowser, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.FileBrowserConfig{Routes: plugin.FileBrowserRoutes{Download: "x.export"}}}}
		}},
		{"table reveal needs a RevealsSecret route", "reveal must reference a route marked RevealsSecret", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "table", Label: "Table", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TableConfig{
				Columns: []plugin.Column{{Key: "token", Label: "Token", Redacted: true, Reveal: "x.list"}},
			}}}
		}},
		{"table reveal needs a redacted column", "has a reveal route but is not redacted", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.token", Method: plugin.MethodGet, Permission: "x.admin", Risk: plugin.RiskPrivileged, RevealsSecret: true, Handle: noop})
			m.Resources = []plugin.ResourceType{{Kind: "key", Title: "Keys", List: plugin.DataSource{RouteID: "x.list"}, Columns: []plugin.Column{{Key: "token", Label: "Token", Reveal: "x.token"}}}}
		}},
		{"redact credentials path", "redactCredentials path", func(_ *plugin.Manifest, r *[]plugin.Route) {
			(*r)[0].RedactCredentials = []string{"env[0].value"}
		}},
		{"show-once route read by GET", "must be the write that creates it", func(_ *plugin.Manifest, r *[]plugin.Route) {
			(*r)[0].ShowOnce = []string{"secret"}
		}},
		{"bulk action on a show-once route", "a bulk run cannot show each one", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.key.create", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, ShowOnce: []string{"secret"}, Handle: noop})
			m.Actions = []plugin.Action{{ID: "rotate", Label: "Rotate", RouteID: "x.key.create", Bulk: true}}
		}},
		{"form submits to a show-once route", "which shows a secret once; only an action may run it", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.key.create", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, ShowOnce: []string{"secret"}, Handle: noop})
			m.Tabs = []plugin.Panel{{Key: "form", Label: "Form", Type: plugin.PanelForm, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.FormPanelConfig{SubmitRouteID: "x.key.create"}}}
		}},
		{"panel reads a show-once route", "which shows a secret once; only an action may run it", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.key.create", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, ShowOnce: []string{"secret"}, Handle: noop})
			m.Tabs = []plugin.Panel{{Key: "detail", Label: "Detail", Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "x.key.create"}}}
		}},
		{"file browser upload route requires file input", "without a file input schema", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.upload", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, Handle: noop})
			m.Tabs = []plugin.Panel{{Key: "files", Label: "Files", Type: plugin.PanelFileBrowser, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.FileBrowserConfig{Upload: plugin.FileUploadConfig{RouteID: "x.upload"}}}}
		}},
		{"file browser upload limit must fit the gateway cap", "upload.maxBytes must be between", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.upload", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, Handle: noop, Input: &plugin.Schema{Groups: []plugin.Group{{Name: "Upload", Fields: []plugin.Field{{Key: "files", Label: "Files", Type: plugin.FieldFile}}}}}})
			m.Tabs = []plugin.Panel{{Key: "files", Label: "Files", Type: plugin.PanelFileBrowser, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.FileBrowserConfig{Upload: plugin.FileUploadConfig{RouteID: "x.upload", MaxBytes: plugin.MaxUploadBytes + 1}}}}
		}},
		{"terminal snippets need a list route", "snippets.listRouteId is required", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "term", Label: "Term", Type: plugin.PanelTerminal, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TerminalConfig{Snippets: &plugin.TerminalSnippets{}}}}
		}},
		{"terminal snippet run route must be a write route", "snippets.runRouteId references route \"x.list\" with invalid write method", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "term", Label: "Term", Type: plugin.PanelTerminal, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TerminalConfig{Snippets: &plugin.TerminalSnippets{ListRouteID: "x.list", RunRouteID: "x.list"}}}}
		}},
		{"terminal pane cap is bounded", "maxPanes must be between 0 and 16", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "term", Label: "Term", Type: plugin.PanelTerminal, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TerminalConfig{MaxPanes: 17}}}
		}},
		{"terminal shell kind is known", "shell \"cisco\" is not \"posix\"", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "term", Label: "Term", Type: plugin.PanelTerminal, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.TerminalConfig{Shell: "cisco"}}}
		}},
		{"form submit route must be write method", "invalid write method", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "form", Label: "Form", Type: plugin.PanelForm, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.FormPanelConfig{SubmitRouteID: "x.list"}}}
		}},
		{"form submit method must be write method", "submitMethod has invalid write method", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.write", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, Handle: noop})
			m.Tabs = []plugin.Panel{{Key: "form", Label: "Form", Type: plugin.PanelForm, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.FormPanelConfig{SubmitRouteID: "x.write", SubmitMethod: plugin.MethodGet}}}
		}},
		{"code editor save method must be write method", "saveMethod has invalid write method", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.write", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, Handle: noop})
			m.Tabs = []plugin.Panel{{Key: "editor", Label: "Editor", Type: plugin.PanelCodeEditor, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.CodeEditorConfig{SaveRouteID: "x.write", SaveMethod: plugin.MethodWS}}}
		}},
		{"kv write route must be write method", "invalid write method", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "kv", Label: "KV", Type: plugin.PanelKV, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.KVConfig{WriteRouteID: "x.list"}}}
		}},
		{"graph expand route must exist", "expandRouteId references unknown route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "graph", Label: "Graph", Type: plugin.PanelGraph, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.GraphConfig{ExpandRouteID: "ghost"}}}
		}},
		{"graph expand route must be a read route", "invalid read method", func(m *plugin.Manifest, r *[]plugin.Route) {
			*r = append(*r, plugin.Route{ID: "x.write", Method: plugin.MethodPost, Permission: "x.write", Risk: plugin.RiskWrite, Handle: noop})
			m.Tabs = []plugin.Panel{{Key: "graph", Label: "Graph", Type: plugin.PanelGraph, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.GraphConfig{ExpandRouteID: "x.write"}}}
		}},
		{"graph layout must be supported", "layout \"radial\" is not supported", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "graph", Label: "Graph", Type: plugin.PanelGraph, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.GraphConfig{Layout: "radial"}}}
		}},
		{"http client execute route must be write method", "invalid write method", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "http", Label: "HTTP", Type: plugin.PanelHTTPClient, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.HTTPClientConfig{ExecuteRouteID: "x.list"}}}
		}},
		{"remote desktop requires source", "missing a source", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "desktop", Label: "Desktop", Type: plugin.PanelRemoteDesktop, Config: plugin.RemoteDesktopConfig{}}}
		}},
		{"remote desktop source must be stream", "invalid stream method", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Tabs = []plugin.Panel{{Key: "desktop", Label: "Desktop", Type: plugin.PanelRemoteDesktop, Source: &plugin.DataSource{RouteID: "x.list"}, Config: plugin.RemoteDesktopConfig{}}}
		}},
		{"table layout on scalar items", "table layout on \"g.columns\" needs object items", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "g", Fields: []plugin.Field{{Key: "columns", Label: "C", Type: plugin.FieldArray, Layout: plugin.FieldLayoutTable, Item: &plugin.Field{Type: plugin.FieldText}}}}}}
		}},
		{"table layout with a multi-line cell", "cannot show \"textarea\" field \"note\" in a cell", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "g", Fields: []plugin.Field{{Key: "columns", Label: "C", Type: plugin.FieldArray, Layout: plugin.FieldLayoutTable, Item: &plugin.Field{Type: plugin.FieldObject, Fields: []plugin.Field{{Key: "note", Label: "N", Type: plugin.FieldTextarea}}}}}}}}
		}},
		{"table layout on a non-array field", "layout \"table\" on \"object\" field \"g.columns\" needs an array field", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "g", Fields: []plugin.Field{{Key: "columns", Label: "C", Type: plugin.FieldObject, Layout: plugin.FieldLayoutTable, Fields: []plugin.Field{{Key: "name", Label: "N", Type: plugin.FieldText}}}}}}}
		}},
		{"table layout on a field inside array items", "layout \"table\" on \"text\" field", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "g", Fields: []plugin.Field{{Key: "columns", Label: "C", Type: plugin.FieldArray, Item: &plugin.Field{Type: plugin.FieldObject, Fields: []plugin.Field{{Key: "name", Label: "N", Type: plugin.FieldText, Layout: plugin.FieldLayoutTable}}}}}}}}
		}},
		{"unknown field layout", "has unknown layout \"grid\"", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "g", Fields: []plugin.Field{{Key: "columns", Label: "C", Type: plugin.FieldArray, Layout: "grid", Item: &plugin.Field{Type: plugin.FieldText}}}}}}
		}},
		{"action without a label", "action \"a\" is missing a Label", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", RouteID: "x.list", IconOnly: true}}
		}},
		{"action noun without a plural", "action \"a\" noun needs both its one and other forms", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", Noun: &plugin.Noun{One: "session"}}}
		}},
		{"action singular consequence without a noun", "action \"a\" confirmTextOne needs a noun and a confirmText", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", ConfirmText: "Rows go.", ConfirmTextOne: "The row goes."}}
		}},
		{"action verb without a noun", "action \"a\" verb needs a noun", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", Verb: "Cancel"}}
		}},
		{"action target with a foreign token", "action \"a\" target \"${response.id}\": tokens are ${record.*}, ${resource.*}, ${panel.*}, ${input.*}, ${option.*} or ${connection.*}", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", Target: "${response.id}"}}
		}},
		{"action confirm phrase with a bare token", "action \"a\" confirmPhrase \"${pid}\": tokens are", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", ConfirmPhrase: "${pid}"}}
		}},
		{"confirm text with an unknown resource key", "${resource.*} names a resource identity key", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", ConfirmText: "Drop ${resource.database}?"}}
		}},
		{"confirm phrase with an unknown connection key", "${connection.*} names id, name or protocol", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", ConfirmPhrase: "${connection.host}"}}
		}},
		{"input token without an input schema", "${input.*} needs a route with an Input schema", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", ConfirmPhrase: "${input.selector}"}}
		}},
		{"input token naming an undeclared field", "${input.selector} is not a field of the route's Input", func(m *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Input = &plugin.Schema{Groups: []plugin.Group{{Name: "x", Fields: []plugin.Field{{Key: "ids", Label: "IDs", Type: plugin.FieldText}}}}}
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", ConfirmPhrase: "${input.selector}"}}
		}},
		{"input token naming a secret field", "${input.password} is a secret", func(m *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Input = &plugin.Schema{Groups: []plugin.Group{{Name: "x", Fields: []plugin.Field{{Key: "password", Label: "Password", Type: plugin.FieldPassword, Secret: true}}}}}
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", Target: "user with ${input.password}"}}
		}},
		{"option token naming a field without options", "${option.vmid} names a field with Options or an OptionsSource", func(m *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Input = &plugin.Schema{Groups: []plugin.Group{{Name: "x", Fields: []plugin.Field{{Key: "vmid", Label: "VMID", Type: plugin.FieldText}}}}}
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", Target: "${option.vmid}"}}
		}},
		{"option token naming an undeclared field", "${option.vmid} is not a field of the route's Input", func(m *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Input = &plugin.Schema{Groups: []plugin.Group{{Name: "x", Fields: []plugin.Field{{Key: "ids", Label: "IDs", Type: plugin.FieldText}}}}}
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", Target: "${option.vmid}"}}
		}},
		{"criticalWhen on a write route", "has criticalWhen but its risk is \"write\"", func(_ *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Risk = plugin.RiskWrite
			(*rs)[0].Input = &plugin.Schema{Groups: []plugin.Group{{Name: "x", Fields: []plugin.Field{{Key: "all", Label: "All", Type: plugin.FieldToggle}}}}}
			(*rs)[0].CriticalWhen = &plugin.Condition{AllOf: []plugin.Rule{{Field: "all", Op: plugin.OpEq, Value: true}}}
		}},
		{"critical on a write route", "is critical but its risk is \"write\"; only destructive or privileged", func(_ *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Risk = plugin.RiskWrite
			(*rs)[0].Critical = true
		}},
		{"critical on a safe route", "is critical but its risk is \"safe\"", func(_ *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Risk = plugin.RiskSafe
			(*rs)[0].Critical = true
		}},
		{"criticalWhen together with critical", "sets both critical and criticalWhen", func(_ *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Risk = plugin.RiskDestructive
			(*rs)[0].Critical = true
			(*rs)[0].Input = &plugin.Schema{Groups: []plugin.Group{{Name: "x", Fields: []plugin.Field{{Key: "all", Label: "All", Type: plugin.FieldToggle}}}}}
			(*rs)[0].CriticalWhen = &plugin.Condition{AllOf: []plugin.Rule{{Field: "all", Op: plugin.OpEq, Value: true}}}
		}},
		{"criticalWhen over an undeclared field", "criticalWhen references \"everything\", which is not a field of its Input", func(_ *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Risk = plugin.RiskDestructive
			(*rs)[0].Input = &plugin.Schema{Groups: []plugin.Group{{Name: "x", Fields: []plugin.Field{{Key: "all", Label: "All", Type: plugin.FieldToggle}}}}}
			(*rs)[0].CriticalWhen = &plugin.Condition{Not: &plugin.Condition{AllOf: []plugin.Rule{{Field: "everything", Op: plugin.OpEq, Value: true}}}}
		}},
		{"criticalWhen without an input", "has criticalWhen but no Input schema", func(_ *plugin.Manifest, rs *[]plugin.Route) {
			(*rs)[0].Risk = plugin.RiskDestructive
			(*rs)[0].CriticalWhen = &plugin.Condition{AllOf: []plugin.Rule{{Field: "all", Op: plugin.OpEq, Value: true}}}
		}},
		{"action references unknown route", "references unknown route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "ghost"}}
		}},
		{"action success references unknown tab", "onSuccess.selectTab", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", OnSuccess: &plugin.ActionSuccess{SelectTab: "ghost"}}}
		}},
		{"action terminal input references unknown tab", "onSuccess.effects[0].terminalInput.tab", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", OnSuccess: &plugin.ActionSuccess{Effects: []plugin.ActionEffect{{Type: plugin.ActionEffectTerminalInput, TerminalInput: &plugin.TerminalInputEffect{Tab: "ghost", Text: "uptime"}}}}}}
		}},
		{"action terminal input missing source", "onSuccess.effects[0].terminalInput requires text or resultField", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", OnSuccess: &plugin.ActionSuccess{Effects: []plugin.ActionEffect{{Type: plugin.ActionEffectTerminalInput, TerminalInput: &plugin.TerminalInputEffect{Tab: "overview"}}}}}}
		}},
		{"action terminal input missing payload", "onSuccess.effects[0].terminalInput is required", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", OnSuccess: &plugin.ActionSuccess{Effects: []plugin.ActionEffect{{Type: plugin.ActionEffectTerminalInput}}}}}
		}},
		{"action navigate unknown target", "is not a known target", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", OnSuccess: &plugin.ActionSuccess{Navigate: "sideways"}}}
		}},
		{"header action references unknown action", "headerAction \"ghost\" references unknown action", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.HeaderActions = []string{"ghost"}
		}},
		{"default node names no tree group", "default node \"ghost\" is not a tree group", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.DefaultNode = "ghost"
		}},
		{"scope filter missing label", "is missing a label", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "ns", OptionsSource: &plugin.DataSource{RouteID: "x.list"}}}
		}},
		{"scope select without choices", "has no choices", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "ns", Label: "Namespace"}}
		}},
		{"scope optionsSource unknown route", "optionsSource references unknown route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "ns", Label: "Namespace", OptionsSource: &plugin.DataSource{RouteID: "ghost"}}}
		}},
		{"scope watchSource unknown route", "watchSource references unknown route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "ns", Label: "Namespace", OptionsSource: &plugin.DataSource{RouteID: "x.list"}, WatchSource: &plugin.DataSource{RouteID: "ghost"}}}
		}},
		{"scope watchSource must be websocket", "watchSource route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "ns", Label: "Namespace", OptionsSource: &plugin.DataSource{RouteID: "x.list"}, WatchSource: &plugin.DataSource{RouteID: "x.list"}}}
		}},
		{"scope multiple select without choices", "has no choices", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "ns", Label: "Namespace", Control: plugin.ScopeSelect, Multiple: true}}
		}},
		{"scope autocomplete without choices", "has no choices", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "ns", Label: "Namespace", Control: plugin.ScopeAutoComplete}}
		}},
		{"scope invalid control", "invalid control", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "ns", Label: "Namespace", Control: plugin.ScopeControl("combo"), Options: []plugin.FilterOption{{Value: "default"}}}}
		}},
		{"scope search cannot be multiple", "is a search but declares multiple", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "q", Label: "Search", Control: plugin.ScopeSearch, Multiple: true}}
		}},
		{"scope toggle without option", "declares no option", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Scope = []plugin.ScopeFilter{{Param: "sys", Label: "System", Control: plugin.ScopeToggle}}
		}},
		{"action panel config references unknown save route", "saveRouteId references unknown route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", RouteID: "x.list", Open: plugin.OpenDialog, Panel: plugin.PanelCodeEditor, Config: plugin.CodeEditorConfig{SaveRouteID: "ghost"}}}
		}},
		{"stream references non-ws route", "non-WS route", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Streams = []plugin.Stream{{ID: "s", Kind: plugin.StreamLogs, RouteID: "x.list"}}
		}},
		{"resource references unknown action", "references unknown action", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Resources = []plugin.ResourceType{{Kind: "k", Title: "K", List: plugin.DataSource{RouteID: "x.list"}, Actions: plugin.ResourceActions{Detail: []string{"ghost"}}}}
		}},
		{"detail default tab references unknown tab", "defaultTab references unknown tab", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Resources = []plugin.ResourceType{{
				Kind: "k", Title: "K", List: plugin.DataSource{RouteID: "x.list"},
				Detail: plugin.DetailView{DefaultTab: "ghost", Tabs: []plugin.Panel{{Key: "overview", Label: "Overview", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "x.list"}}}},
			}}
		}},
		{"credential ref missing selector", "missing Credential selector", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "Auth"}}}
			m.Config.Groups[0].Fields = append(m.Config.Groups[0].Fields, plugin.Field{Key: "cred", Label: "Cred", Type: plugin.FieldCredentialRef})
		}},
		{"credential ref unknown kind", "unknown credential kind", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "Auth"}}}
			m.Config.Groups[0].Fields = append(m.Config.Groups[0].Fields, plugin.Field{
				Key: "cred", Label: "Cred", Type: plugin.FieldCredentialRef,
				Credential: &plugin.CredentialSelector{Kind: "made_up"},
			})
		}},
		{"credential kind duplicates existing catalog", "duplicate credential kind", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "Auth"}}}
			m.CredentialKinds = []plugin.CredentialKindInfo{{
				Kind: plugin.CredentialKindDBPassword, Label: "Database password",
				Fields: []plugin.Field{plugin.CredentialSecretField(plugin.Field{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true})},
			}}
			m.Config.Groups[0].Fields = append(m.Config.Groups[0].Fields, plugin.Field{
				Key: "cred", Label: "Cred", Type: plugin.FieldCredentialRef,
				Credential: &plugin.CredentialSelector{Kind: plugin.CredentialKindDBPassword},
			})
		}},
		{"credential kind protocol list is derived", "must not declare CompatibleProtocols", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "Auth"}}}
			m.CredentialKinds = []plugin.CredentialKindInfo{{
				Kind: "custom_password", Label: "Custom password",
				Fields:              []plugin.Field{plugin.CredentialSecretField(plugin.Field{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true})},
				CompatibleProtocols: []string{"x"},
			}}
			m.Config.Groups[0].Fields = append(m.Config.Groups[0].Fields, plugin.Field{
				Key: "cred", Label: "Cred", Type: plugin.FieldCredentialRef,
				Credential: &plugin.CredentialSelector{Kind: "custom_password"},
			})
		}},
		{"credential kind public cannot be secret", "cannot be both secret and public", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "Auth"}}}
			m.CredentialKinds = []plugin.CredentialKindInfo{{
				Kind: "custom_password", Label: "Custom password",
				Fields: []plugin.Field{{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true, Secret: true, Public: true}},
			}}
			m.Config.Groups[0].Fields = append(m.Config.Groups[0].Fields, plugin.Field{
				Key: "cred", Label: "Cred", Type: plugin.FieldCredentialRef,
				Credential: &plugin.CredentialSelector{Kind: "custom_password"},
			})
		}},
		{"credential kind field must persist", "must be either secret or public", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "Auth"}}}
			m.CredentialKinds = []plugin.CredentialKindInfo{{
				Kind: "custom_password", Label: "Custom password",
				Fields: []plugin.Field{
					{Key: "username", Label: "Username", Type: plugin.FieldText, Required: true},
					plugin.CredentialSecretField(plugin.Field{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true}),
				},
			}}
			m.Config.Groups[0].Fields = append(m.Config.Groups[0].Fields, plugin.Field{
				Key: "cred", Label: "Cred", Type: plugin.FieldCredentialRef,
				Credential: &plugin.CredentialSelector{Kind: "custom_password"},
			})
		}},
		{"credential kind rejects broad schema features", "uses unsupported schema features", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.Config = plugin.Schema{Groups: []plugin.Group{{Name: "Auth"}}}
			m.CredentialKinds = []plugin.CredentialKindInfo{{
				Kind: "custom_password", Label: "Custom password",
				Fields: []plugin.Field{plugin.CredentialSecretField(plugin.Field{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true, Options: []plugin.Option{{Label: "A", Value: "a"}}})},
			}}
			m.Config.Groups[0].Fields = append(m.Config.Groups[0].Fields, plugin.Field{
				Key: "cred", Label: "Cred", Type: plugin.FieldCredentialRef,
				Credential: &plugin.CredentialSelector{Kind: "custom_password"},
			})
		}},
		{"credential kind declared but unused", "declared but not used", func(m *plugin.Manifest, _ *[]plugin.Route) {
			m.CredentialKinds = []plugin.CredentialKindInfo{{
				Kind: "custom_password", Label: "Custom password",
				Fields: []plugin.Field{plugin.CredentialSecretField(plugin.Field{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true})},
			}}
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, routes := base()
			tc.mut(&m, &routes)
			err := plugin.Validate(m, routes)
			if err == nil {
				t.Fatalf("expected validation error containing %q", tc.want)
			}
			if !contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestValidateAcceptsGoodManifest(t *testing.T) {
	m, routes := sampleManifest()
	if err := plugin.Validate(m, routes); err != nil {
		t.Errorf("valid manifest rejected: %v", err)
	}
}

func TestValidateAcceptsRemoteDesktopConfig(t *testing.T) {
	stream := func(_ *plugin.RequestContext, _ plugin.ClientStream) error { return nil }
	m := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion,
		Name:       "desktop",
		Title:      "Desktop",
		Category:   plugin.CategoryRemoteDesktop,
		Layout:     plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{
			plugin.TransportDirect,
		},
		Tabs: []plugin.Panel{{
			Key: "desktop", Label: "Desktop", Type: plugin.PanelRemoteDesktop,
			Source: &plugin.DataSource{RouteID: "desktop.stream", Method: plugin.MethodWS},
			Config: plugin.RemoteDesktopConfig{Resize: true, Clipboard: true},
		}},
		Streams: []plugin.Stream{{ID: "desktop.stream", Kind: plugin.StreamDesktop, RouteID: "desktop.stream"}},
	}
	routes := []plugin.Route{{
		ID: "desktop.stream", Method: plugin.MethodWS, Permission: "desktop.use",
		Risk: plugin.RiskPrivileged, Stream: stream,
	}}
	if err := plugin.Validate(m, routes); err != nil {
		t.Fatalf("valid remote desktop manifest rejected: %v", err)
	}
}

func TestValidateAcceptsSplitAndTaskProgressPanels(t *testing.T) {
	stream := func(_ *plugin.RequestContext, _ plugin.ClientStream) error { return nil }
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	m := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion,
		Name:       "task",
		Title:      "Task",
		Category:   plugin.CategoryOther,
		Layout:     plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{
			plugin.TransportDirect,
		},
		Tabs: []plugin.Panel{{
			Key:   "work",
			Label: "Work",
			Type:  plugin.PanelSplit,
			Config: plugin.SplitConfig{
				Orientation: plugin.SplitHorizontal,
				Panels: []plugin.SplitPanel{
					{
						Panel: plugin.Panel{
							Key: "rows", Label: "Rows", Type: plugin.PanelTable,
							Source: &plugin.DataSource{RouteID: "task.rows"},
						},
						Size: 40,
					},
					{
						Panel: plugin.Panel{
							Key: "run", Label: "Run", Type: plugin.PanelTaskProgress,
							Source: &plugin.DataSource{RouteID: "task.run", Method: plugin.MethodWS},
							Config: plugin.TaskProgressConfig{
								CancelRouteID: "task.cancel",
								RetryRouteID:  "task.retry",
							},
						},
						Size: 60,
					},
				},
			},
		}},
		Streams: []plugin.Stream{{ID: "task.run", Kind: plugin.StreamTask, RouteID: "task.run"}},
	}
	routes := []plugin.Route{
		{ID: "task.rows", Method: plugin.MethodGet, Permission: "task.read", Risk: plugin.RiskSafe, Handle: noop},
		{ID: "task.run", Method: plugin.MethodWS, Permission: "task.read", Risk: plugin.RiskSafe, Stream: stream},
		{ID: "task.cancel", Method: plugin.MethodPost, Permission: "task.write", Risk: plugin.RiskWrite, Handle: noop},
		{ID: "task.retry", Method: plugin.MethodPost, Permission: "task.write", Risk: plugin.RiskWrite, Handle: noop},
	}
	if err := plugin.Validate(m, routes); err != nil {
		t.Fatalf("valid split/task manifest rejected: %v", err)
	}
}

func TestValidateAcceptsWasmPanel(t *testing.T) {
	stream := func(_ *plugin.RequestContext, _ plugin.ClientStream) error { return nil }
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	m := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion,
		Name:       "wasm",
		Title:      "WASM",
		Category:   plugin.CategoryOther,
		Layout:     plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{
			plugin.TransportDirect,
		},
		Tabs: []plugin.Panel{{
			Key:   "app",
			Label: "App",
			Type:  plugin.PanelWasm,
			Config: plugin.WasmConfig{
				Entry:   "app.wasm",
				Runtime: plugin.WasmRuntimeGo,
				Boot:    plugin.WasmBoot{Scripts: []string{"wasm_exec.js"}},
				Assets: []plugin.WasmAsset{
					{Path: "wasm_exec.js", MIME: "text/javascript", Source: plugin.DataSource{RouteID: "wasm.asset", Params: map[string]string{"path": "wasm_exec.js"}}},
					{Path: "app.wasm", MIME: "application/wasm", Source: plugin.DataSource{RouteID: "wasm.asset", Params: map[string]string{"path": "app.wasm"}}},
				},
				Bridge: plugin.WasmBridge{
					Routes:  []plugin.WasmBridgeRoute{{RouteID: "wasm.state", Method: plugin.MethodGet}},
					Streams: []plugin.WasmBridgeStream{{RouteID: "wasm.events"}},
				},
			},
		}},
	}
	routes := []plugin.Route{
		{ID: "wasm.asset", Method: plugin.MethodGet, Permission: "wasm.read", Risk: plugin.RiskSafe, Handle: noop},
		{ID: "wasm.state", Method: plugin.MethodGet, Permission: "wasm.read", Risk: plugin.RiskSafe, Handle: noop},
		{ID: "wasm.events", Method: plugin.MethodWS, Permission: "wasm.read", Risk: plugin.RiskSafe, Stream: stream},
	}
	if err := plugin.Validate(m, routes); err != nil {
		t.Fatalf("valid wasm manifest rejected: %v", err)
	}
}

func TestValidateRejectsBadCanvasPanel(t *testing.T) {
	stream := func(_ *plugin.RequestContext, _ plugin.ClientStream) error { return nil }
	base := func() (plugin.Manifest, []plugin.Route) {
		return plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion,
			Name:       "canvas",
			Title:      "Canvas",
			Category:   plugin.CategoryOther,
			Layout:     plugin.LayoutTabs,
			SupportedTransports: []plugin.Transport{
				plugin.TransportDirect,
			},
			Tabs: []plugin.Panel{{
				Key:    "surface",
				Label:  "Surface",
				Type:   plugin.PanelCanvas,
				Source: &plugin.DataSource{RouteID: "canvas.stream", Method: plugin.MethodWS},
				Config: plugin.CanvasConfig{},
			}},
			Streams: []plugin.Stream{{ID: "canvas.stream", Kind: plugin.StreamCanvas, RouteID: "canvas.stream"}},
		}, []plugin.Route{
			{ID: "canvas.stream", Method: plugin.MethodWS, Permission: "canvas.read", Risk: plugin.RiskSafe, Stream: stream},
		}
	}
	tests := []struct {
		name string
		want string
		mut  func(*plugin.CanvasConfig)
	}{
		{"scale mode unsupported", "scaleMode", func(c *plugin.CanvasConfig) {
			c.ScaleMode = plugin.CanvasScaleMode("cover")
		}},
		{"partial dimensions rejected", "width and height must be declared together", func(c *plugin.CanvasConfig) {
			c.Width = 1280
		}},
		{"fit dimensions required", "scaleMode fit requires positive width and height", func(c *plugin.CanvasConfig) {
			c.ScaleMode = plugin.CanvasScaleFit
		}},
		{"scroll dimensions required", "scaleMode scroll requires positive width and height", func(c *plugin.CanvasConfig) {
			c.ScaleMode = plugin.CanvasScaleScroll
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, routes := base()
			cfg := m.Tabs[0].Config.(plugin.CanvasConfig)
			tc.mut(&cfg)
			m.Tabs[0].Config = cfg
			err := plugin.Validate(m, routes)
			if err == nil || !contains(err.Error(), tc.want) {
				t.Fatalf("Validate() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestValidateRejectsBadWasmPanel(t *testing.T) {
	stream := func(_ *plugin.RequestContext, _ plugin.ClientStream) error { return nil }
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	base := func() (plugin.Manifest, []plugin.Route) {
		return plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion,
			Name:       "wasm",
			Title:      "WASM",
			Category:   plugin.CategoryOther,
			Layout:     plugin.LayoutTabs,
			SupportedTransports: []plugin.Transport{
				plugin.TransportDirect,
			},
			Tabs: []plugin.Panel{{
				Key:   "app",
				Label: "App",
				Type:  plugin.PanelWasm,
				Config: plugin.WasmConfig{
					Entry: "app.wasm",
					Assets: []plugin.WasmAsset{
						{Path: "app.wasm", Source: plugin.DataSource{RouteID: "wasm.asset"}},
					},
					Bridge: plugin.WasmBridge{
						Routes:  []plugin.WasmBridgeRoute{{RouteID: "wasm.state", Method: plugin.MethodGet}},
						Streams: []plugin.WasmBridgeStream{{RouteID: "wasm.events"}},
					},
				},
			}},
		}, []plugin.Route{
			{ID: "wasm.asset", Method: plugin.MethodGet, Permission: "wasm.read", Risk: plugin.RiskSafe, Handle: noop},
			{ID: "wasm.state", Method: plugin.MethodGet, Permission: "wasm.read", Risk: plugin.RiskSafe, Handle: noop},
			{ID: "wasm.events", Method: plugin.MethodWS, Permission: "wasm.read", Risk: plugin.RiskSafe, Stream: stream},
		}
	}
	tests := []struct {
		name string
		want string
		mut  func(*plugin.WasmConfig, *[]plugin.Route)
	}{
		{"entry not declared", "entry", func(c *plugin.WasmConfig, _ *[]plugin.Route) { c.Entry = "missing.wasm" }},
		{"entry required", "entry is required", func(c *plugin.WasmConfig, _ *[]plugin.Route) { c.Entry = "" }},
		{"runtime unsupported", "runtime", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.Runtime = plugin.WasmRuntime("native")
		}},
		{"scale mode unsupported", "scaleMode", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.ScaleMode = plugin.WasmScaleMode("cover")
		}},
		{"partial dimensions rejected", "width and height must be declared together", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.Width = 1280
		}},
		{"fit dimensions required", "scaleMode fit requires width and height", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.ScaleMode = plugin.WasmScaleFit
		}},
		{"boot script not declared", "boot.scripts", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.Boot.Scripts = []string{"missing.js"}
		}},
		{"asset path required", "assets[0].path is required", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.Entry = ""
			c.Assets[0].Path = ""
		}},
		{"asset path duplicated", "duplicated", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.Assets = append(c.Assets, c.Assets[0])
		}},
		{"asset source unknown", "assets[0].source references unknown route", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.Assets[0].Source.RouteID = "ghost"
		}},
		{"bridge route wrong method", "declares method", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.Bridge.Routes[0].Method = plugin.MethodPost
		}},
		{"bridge route cannot be stream", "references stream route", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.Bridge.Routes[0].RouteID = "wasm.events"
		}},
		{"bridge stream must be ws", "invalid stream method", func(c *plugin.WasmConfig, _ *[]plugin.Route) {
			c.Bridge.Streams[0].RouteID = "wasm.state"
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, routes := base()
			cfg := m.Tabs[0].Config.(plugin.WasmConfig)
			tc.mut(&cfg, &routes)
			m.Tabs[0].Config = cfg
			err := plugin.Validate(m, routes)
			if err == nil {
				t.Fatalf("expected validation error containing %q", tc.want)
			}
			if !contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestValidateAllowsForwardAgentWithoutAddress(t *testing.T) {
	noop := func(_ *plugin.RequestContext) (any, error) { return nil, nil }
	m := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion,
		Name:       "x",
		Title:      "X",
		Category:   plugin.CategoryOther,
		Layout:     plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{
			plugin.TransportAgent,
		},
		Agent: &plugin.AgentProfile{Proxy: plugin.ProxyTarget{
			Mode:    plugin.AgentTCP,
			Risk:    plugin.RiskPrivileged,
			Forward: true,
		}},
	}
	routes := []plugin.Route{
		{ID: "x.list", Method: plugin.MethodGet, Permission: "x.read", Risk: plugin.RiskSafe, Handle: noop},
	}
	if err := plugin.Validate(m, routes); err != nil {
		t.Fatalf("forwarded agent without fixed address should validate: %v", err)
	}
}

func TestValidateRejectsBadWebProxyPanel(t *testing.T) {
	base := func() plugin.Manifest {
		return plugin.Manifest{
			APIVersion: plugin.CurrentAPIVersion,
			Name:       "web",
			Title:      "Web",
			Category:   plugin.CategoryOther,
			Layout:     plugin.LayoutTabs,
			SupportedTransports: []plugin.Transport{
				plugin.TransportAgent,
			},
			Agent: &plugin.AgentProfile{Proxy: plugin.ProxyTarget{Mode: plugin.AgentHTTP, Address: "https://example.test"}},
			Tabs: []plugin.Panel{{
				Key:    "surface",
				Label:  "Surface",
				Type:   plugin.PanelWebProxy,
				Config: plugin.WebProxyConfig{Path: "/"},
			}},
		}
	}
	tests := []struct {
		name string
		want string
		mut  func(*plugin.WebProxyConfig)
	}{
		{"absolute URL rejected", "path", func(c *plugin.WebProxyConfig) {
			c.Path = "https://example.test/"
		}},
		{"protocol-relative URL rejected", "path", func(c *plugin.WebProxyConfig) {
			c.Path = "//example.test/"
		}},
		{"capability unsupported", "capabilities[0]", func(c *plugin.WebProxyConfig) {
			c.Capabilities = []plugin.WebProxyCapability{"camera"}
		}},
		{"capability duplicated", "duplicated", func(c *plugin.WebProxyConfig) {
			c.Capabilities = []plugin.WebProxyCapability{
				plugin.WebProxyCapabilityClipboard,
				plugin.WebProxyCapabilityClipboard,
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := base()
			cfg := m.Tabs[0].Config.(plugin.WebProxyConfig)
			tc.mut(&cfg)
			m.Tabs[0].Config = cfg
			err := plugin.Validate(m, nil)
			if err == nil {
				t.Fatalf("expected validation error containing %q", tc.want)
			}
			if !contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

// TestPanelConfigWireFormat locks the JSON the browser receives for a panel
// config: typed structs serialize to the same camelCase keys the renderer reads,
// and zero-value fields are omitted.
func TestPanelConfigWireFormat(t *testing.T) {
	files := plugin.FileBrowserConfig{
		Routes:   plugin.FileBrowserRoutes{Read: "sftp.read"},
		Writable: true,
		Upload:   plugin.FileUploadConfig{RouteID: "sftp.upload", FieldName: "files"},
	}
	b, err := json.Marshal(files)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	routes := got["routes"].(map[string]any)
	upload := got["upload"].(map[string]any)
	if routes["read"] != "sftp.read" || got["writable"] != true || upload["routeId"] != "sftp.upload" || upload["fieldName"] != "files" {
		t.Fatalf("file browser wire format unexpected: %s", b)
	}
	if _, ok := routes["download"]; ok {
		t.Fatalf("zero-value fields should be omitted: %s", b)
	}

	// A disabled terminal config serializes to an empty object (all omitempty).
	if b, _ := json.Marshal(plugin.TerminalConfig{}); string(b) != "{}" {
		t.Fatalf("empty terminal config = %s, want {}", b)
	}
}

// recordingBase is a minimal manifest with a terminal + desktop stream, used to
// exercise recording-declaration validation.
func recordingBase() (plugin.Manifest, []plugin.Route) {
	stream := func(_ *plugin.RequestContext, _ plugin.ClientStream) error { return nil }
	m := plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "rec", Title: "Rec",
		Category: plugin.CategoryOther, Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Streams: []plugin.Stream{
			{ID: "rec.shell", Kind: plugin.StreamTerminal, RouteID: "rec.shell"},
			{ID: "rec.screen", Kind: plugin.StreamDesktop, RouteID: "rec.screen"},
		},
	}
	routes := []plugin.Route{
		{ID: "rec.shell", Method: plugin.MethodWS, Permission: "rec.shell", Risk: plugin.RiskPrivileged, Stream: stream},
		{ID: "rec.screen", Method: plugin.MethodWS, Permission: "rec.screen", Risk: plugin.RiskPrivileged, Stream: stream},
	}
	return m, routes
}

func TestValidateRecordingAccepts(t *testing.T) {
	m, routes := recordingBase()
	m.Recording = []plugin.RecordingCapability{
		{Class: plugin.RecordingTerminal, Formats: []plugin.RecordingFormat{plugin.FormatAsciicastV2}, StreamIDs: []string{"rec.shell"}, Authoritative: true},
		{Class: plugin.RecordingDesktop, Formats: []plugin.RecordingFormat{plugin.FormatWebMCanvas}, StreamIDs: []string{"rec.screen"}},
	}
	if err := plugin.Validate(m, routes); err != nil {
		t.Fatalf("valid terminal+desktop recording rejected: %v", err)
	}
}

func TestValidateRecordingRejects(t *testing.T) {
	tests := []struct {
		name string
		want string
		caps []plugin.RecordingCapability
	}{
		{"invalid class", "invalid class", []plugin.RecordingCapability{
			{Class: "weird", Formats: []plugin.RecordingFormat{plugin.FormatAsciicastV2}},
		}},
		{"duplicate class", "duplicate recording class", []plugin.RecordingCapability{
			{Class: plugin.RecordingTerminal, Formats: []plugin.RecordingFormat{plugin.FormatAsciicastV2}, StreamIDs: []string{"rec.shell"}},
			{Class: plugin.RecordingTerminal, Formats: []plugin.RecordingFormat{plugin.FormatAsciicastV2}},
		}},
		{"no formats", "declares no formats", []plugin.RecordingCapability{
			{Class: plugin.RecordingTerminal, StreamIDs: []string{"rec.shell"}},
		}},
		{"no streams", "declares no streams", []plugin.RecordingCapability{
			{Class: plugin.RecordingTerminal, Formats: []plugin.RecordingFormat{plugin.FormatAsciicastV2}},
		}},
		{"format/class mismatch", "does not support format", []plugin.RecordingCapability{
			{Class: plugin.RecordingTerminal, Formats: []plugin.RecordingFormat{plugin.FormatWebMCanvas}, StreamIDs: []string{"rec.shell"}},
		}},
		{"unknown stream", "references unknown stream", []plugin.RecordingCapability{
			{Class: plugin.RecordingTerminal, Formats: []plugin.RecordingFormat{plugin.FormatAsciicastV2}, StreamIDs: []string{"ghost"}},
		}},
		{"stream kind mismatch", "incompatible kind", []plugin.RecordingCapability{
			{Class: plugin.RecordingDesktop, Formats: []plugin.RecordingFormat{plugin.FormatWebMCanvas}, StreamIDs: []string{"rec.shell"}},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, routes := recordingBase()
			m.Recording = tc.caps
			err := plugin.Validate(m, routes)
			if err == nil {
				t.Fatalf("expected validation error containing %q", tc.want)
			}
			if !contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func newRC(params map[string]string, query url.Values, body string) *plugin.RequestContext {
	return plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, nil, params, query, []byte(body))
}

func TestRequestContextBindTypedNoPanic(t *testing.T) {
	type scaleReq struct {
		Replicas int `json:"replicas" validate:"min=0,max=1000"`
	}

	// JSON number decodes to int — the case that panicked with map[string]any.
	rc := newRC(nil, nil, `{"replicas": 3}`)
	var req scaleReq
	if err := rc.Bind(&req); err != nil {
		t.Fatalf("bind valid: %v", err)
	}
	if req.Replicas != 3 {
		t.Errorf("replicas: want 3, got %d", req.Replicas)
	}

	// Out-of-range fails validation, does not panic.
	rc = newRC(nil, nil, `{"replicas": 99999}`)
	if err := rc.Bind(&scaleReq{}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Errorf("bind out-of-range: want ErrInvalidInput, got %v", err)
	}

	// Wrong type (string where int expected) fails cleanly, no panic.
	rc = newRC(nil, nil, `{"replicas": "lots"}`)
	if err := rc.Bind(&scaleReq{}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Errorf("bind wrong-type: want ErrInvalidInput, got %v", err)
	}

	// Empty body: validation still runs (missing required handled by tags).
	rc = newRC(nil, nil, ``)
	if err := rc.Bind(&scaleReq{}); err != nil {
		t.Errorf("bind empty body: %v", err)
	}
}

func TestSchemaRejectsUnknownFields(t *testing.T) {
	schema := plugin.Schema{Groups: []plugin.Group{{Name: "Input", Fields: []plugin.Field{
		{Key: "name", Label: "Name", Type: plugin.FieldText, Required: true},
		{Key: "upload", Label: "Upload", Type: plugin.FieldFile},
	}}}}
	if err := schema.ValidateValues(map[string]any{"name": "ok"}, nil); err != nil {
		t.Fatalf("valid schema values rejected: %v", err)
	}
	if err := schema.ValidateValues(map[string]any{"name": "ok", "extra": "no"}, nil); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("unknown value field: want ErrInvalidInput, got %v", err)
	}
	if err := schema.ValidateValues(map[string]any{"name": "ok"}, map[string]bool{"ghost": true}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("unknown upload field: want ErrInvalidInput, got %v", err)
	}
}

func TestRequestContextParamAndPage(t *testing.T) {
	q := url.Values{}
	q.Set("limit", "25")
	q.Set("cursor", "abc")
	q.Set("filter", "web")
	q.Set("filter.state", "running")
	q.Set("sort", "-name")
	rc := newRC(map[string]string{"vmid": "101"}, q, "")

	if rc.Param("vmid") != "101" {
		t.Errorf("param vmid: got %q", rc.Param("vmid"))
	}
	page, err := rc.Page()
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if page.Limit != 25 || page.Cursor != "abc" {
		t.Errorf("page limit/cursor: %+v", page)
	}
	if page.Filter["q"] != "web" || page.Filter["state"] != "running" {
		t.Errorf("page filter: %+v", page.Filter)
	}
	if len(page.Sort) != 1 || page.Sort[0].Field != "name" || !page.Sort[0].Desc {
		t.Errorf("page sort: %+v", page.Sort)
	}
}

func TestPageLimitClamp(t *testing.T) {
	q := url.Values{}
	q.Set("limit", "100000")
	page, _ := newRC(nil, q, "").Page()
	if page.Limit != plugin.MaxPageLimit {
		t.Errorf("limit clamp: want %d, got %d", plugin.MaxPageLimit, page.Limit)
	}
}
