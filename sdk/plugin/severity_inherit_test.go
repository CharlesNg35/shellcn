package plugin_test

import (
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestProjectionDetailBadgesInheritColumnSeverities(t *testing.T) {
	states := map[string]plugin.Severity{"active": plugin.SeveritySuccess, "idle": plugin.SeveritySecondary}
	own := map[string]plugin.Severity{"x": plugin.SeverityWarn}
	detail := plugin.ObjectDetailConfig{Sections: []plugin.ObjectDetailSection{{Fields: []plugin.ObjectDetailField{
		{Key: "state", Type: plugin.ColumnBadge},
		{Key: "kind", Type: plugin.ColumnBadge, Severities: own},
		{Key: "plain"},
	}}}}
	m := plugin.Manifest{Resources: []plugin.ResourceType{{
		Kind:    "session",
		Columns: []plugin.Column{{Key: "state", Type: plugin.ColumnBadge, Severities: states}, {Key: "kind", Type: plugin.ColumnBadge, Severities: states}},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{StatusField: "state"},
			Tabs: []plugin.Panel{
				{Key: "overview", Type: plugin.PanelObjectDetail, Config: detail},
				{Key: "dash", Type: plugin.PanelDashboard, Config: plugin.DashboardConfig{Cells: []plugin.Panel{{Key: "c", Type: plugin.PanelObjectDetail, Config: detail}}}},
			},
		},
	}}}

	p := plugin.BuildProjection(m, nil)
	r := p.Resources[0]
	if r.Detail.Header.Severities["active"] != plugin.SeveritySuccess {
		t.Fatalf("header severities = %v, want the state column's", r.Detail.Header.Severities)
	}
	fields := r.Detail.Tabs[0].Config.(plugin.ObjectDetailConfig).Sections[0].Fields
	if fields[0].Severities["active"] != plugin.SeveritySuccess {
		t.Fatalf("badge field severities = %v, want the state column's", fields[0].Severities)
	}
	if fields[1].Severities["x"] != plugin.SeverityWarn || len(fields[1].Severities) != 1 {
		t.Fatalf("declared field severities were overridden: %v", fields[1].Severities)
	}
	if fields[2].Severities != nil {
		t.Fatalf("non-badge field got severities: %v", fields[2].Severities)
	}
	cell := r.Detail.Tabs[1].Config.(plugin.DashboardConfig).Cells[0].Config.(plugin.ObjectDetailConfig)
	if cell.Sections[0].Fields[0].Severities["idle"] != plugin.SeveritySecondary {
		t.Fatalf("dashboard cell badge did not inherit: %v", cell.Sections[0].Fields[0].Severities)
	}
	if detail.Sections[0].Fields[0].Severities != nil || m.Resources[0].Detail.Header.Severities != nil {
		t.Fatal("projection mutated the manifest")
	}
}
