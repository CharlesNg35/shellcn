package plugin

// inheritSeverities fills the badge colours a resource's detail view leaves
// undeclared from the list column with the same key, so a value is coloured
// the same in the list, the detail header and the detail fields. The manifest
// is never mutated: changed resources are copied.
func inheritSeverities(resources []ResourceType) []ResourceType {
	if len(resources) == 0 {
		return resources
	}
	out := make([]ResourceType, len(resources))
	for i, r := range resources {
		out[i] = r
		sev := columnSeverities(r.Columns)
		if len(sev) == 0 {
			continue
		}
		h := r.Detail.Header
		if h.StatusField != "" && len(h.Severities) == 0 {
			out[i].Detail.Header.Severities = sev[h.StatusField]
		}
		if len(r.Detail.Tabs) > 0 {
			tabs := make([]Panel, len(r.Detail.Tabs))
			for j, tab := range r.Detail.Tabs {
				tabs[j] = panelWithSeverities(tab, sev)
			}
			out[i].Detail.Tabs = tabs
		}
	}
	return out
}

func columnSeverities(cols []Column) map[string]map[string]Severity {
	var out map[string]map[string]Severity
	for _, c := range cols {
		if len(c.Severities) == 0 {
			continue
		}
		if out == nil {
			out = map[string]map[string]Severity{}
		}
		out[c.Key] = c.Severities
	}
	return out
}

func panelWithSeverities(p Panel, sev map[string]map[string]Severity) Panel {
	p.Config = configWithSeverities(p.Config, sev)
	if len(p.Variants) > 0 {
		variants := make([]PanelVariant, len(p.Variants))
		for i, v := range p.Variants {
			v.Config = configWithSeverities(v.Config, sev)
			variants[i] = v
		}
		p.Variants = variants
	}
	return p
}

func configWithSeverities(cfg PanelConfig, sev map[string]map[string]Severity) PanelConfig {
	switch c := cfg.(type) {
	case ObjectDetailConfig:
		sections := make([]ObjectDetailSection, len(c.Sections))
		for i, s := range c.Sections {
			fields := make([]ObjectDetailField, len(s.Fields))
			for j, f := range s.Fields {
				if f.Type == ColumnBadge && len(f.Severities) == 0 {
					f.Severities = sev[f.Key]
				}
				fields[j] = f
			}
			s.Fields = fields
			sections[i] = s
		}
		c.Sections = sections
		return c
	case DashboardConfig:
		cells := make([]Panel, len(c.Cells))
		for i, cell := range c.Cells {
			cells[i] = panelWithSeverities(cell, sev)
		}
		c.Cells = cells
		return c
	case SplitConfig:
		panels := make([]SplitPanel, len(c.Panels))
		for i, sp := range c.Panels {
			sp.Panel = panelWithSeverities(sp.Panel, sev)
			panels[i] = sp
		}
		c.Panels = panels
		return c
	default:
		return cfg
	}
}
