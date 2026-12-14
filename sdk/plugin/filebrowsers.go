package plugin

// FileBrowser is a file-browser panel as the core finds it in a manifest:
// the listing route and the operations its config declares.
type FileBrowser struct {
	Source DataSource
	Config FileBrowserConfig
}

// FileBrowsers returns every file browser the manifest declares, in
// connection tabs and resource detail tabs, variants included.
func (m Manifest) FileBrowsers() []FileBrowser {
	var out []FileBrowser
	add := func(typ PanelType, src *DataSource, cfg PanelConfig) {
		if typ != PanelFileBrowser || src == nil {
			return
		}
		switch fb := cfg.(type) {
		case FileBrowserConfig:
			out = append(out, FileBrowser{Source: *src, Config: fb})
		case *FileBrowserConfig:
			if fb != nil {
				out = append(out, FileBrowser{Source: *src, Config: *fb})
			}
		}
	}
	tabs := func(panels []Panel) {
		for _, p := range panels {
			add(p.Type, p.Source, p.Config)
			for _, v := range p.Variants {
				add(v.Type, p.Source, v.Config)
			}
		}
	}
	tabs(m.Tabs)
	for _, rt := range m.Resources {
		tabs(rt.Detail.Tabs)
	}
	return out
}

// FileBrowserListing returns the file browser whose listing route is routeID.
func (m Manifest) FileBrowserListing(routeID string) (FileBrowser, bool) {
	for _, fb := range m.FileBrowsers() {
		if fb.Source.RouteID == routeID {
			return fb, true
		}
	}
	return FileBrowser{}, false
}
