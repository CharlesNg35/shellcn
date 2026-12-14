package plugin

import "testing"

func TestFileBrowsersAreFoundInTabsDetailTabsAndVariants(t *testing.T) {
	m := Manifest{
		Tabs: []Panel{
			{Key: "files", Type: PanelFileBrowser, Source: &DataSource{RouteID: "x.list"}, Config: FileBrowserConfig{PathParam: "path"}},
			{Key: "logs", Type: PanelLogStream, Source: &DataSource{RouteID: "x.logs"}},
			{Key: "nosrc", Type: PanelFileBrowser, Config: FileBrowserConfig{}},
			{Key: "vol", Type: PanelTable, Source: &DataSource{RouteID: "x.vol"}, Variants: []PanelVariant{
				{Type: PanelFileBrowser, Config: &FileBrowserConfig{PathParam: "p"}},
			}},
		},
		Resources: []ResourceType{{Kind: "box", Detail: DetailView{Tabs: []Panel{
			{Key: "fs", Type: PanelFileBrowser, Source: &DataSource{RouteID: "x.box.list"}, Config: &FileBrowserConfig{PathParam: "dir"}},
		}}}},
	}
	got := map[string]string{}
	for _, fb := range m.FileBrowsers() {
		got[fb.Source.RouteID] = fb.Config.PathParam
	}
	want := map[string]string{"x.list": "path", "x.vol": "p", "x.box.list": "dir"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("got %v", got)
		}
	}
	if _, ok := m.FileBrowserListing("x.logs"); ok {
		t.Fatal("a log stream is not a file browser")
	}
	if fb, ok := m.FileBrowserListing("x.box.list"); !ok || fb.Config.PathParam != "dir" {
		t.Fatalf("detail tab browser: %+v %v", fb, ok)
	}
}
