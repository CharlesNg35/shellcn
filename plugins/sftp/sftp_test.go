package sftp_test

import (
	"context"
	"testing"

	"github.com/charlesng35/shellcn/plugins/sftp"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestManifestValidates(t *testing.T) {
	plugintest.ValidatePlugin(t, sftp.New())
}

func TestManifestIsFileOnly(t *testing.T) {
	m := sftp.New().Manifest()
	if m.Icon.Value == "folder" {
		t.Fatal("sftp connection icon must not reuse the folder glyph")
	}
	if len(m.Tabs) != 1 || m.Tabs[0].Type != plugin.PanelFileBrowser {
		t.Fatalf("sftp should expose only file_browser tab: %+v", m.Tabs)
	}
	cfg, ok := m.Tabs[0].Config.(plugin.FileBrowserConfig)
	if !ok || cfg.Routes.Move == "" || cfg.Routes.Copy == "" ||
		cfg.Routes.Chmod == "" || cfg.Routes.Archive == "" {
		t.Fatalf("sftp file browser missing bulk affordances: %#v", m.Tabs[0].Config)
	}
	if len(m.Streams) != 0 || len(m.Recording) != 0 {
		t.Fatalf("sftp must not expose streams/recording: streams=%+v recording=%+v", m.Streams, m.Recording)
	}
	for _, route := range sftp.New().Routes() {
		if route.ID == "sftp.shell" {
			t.Fatal("file-only sftp plugin exposed shell route")
		}
	}
}

func TestManifestSurfacesHostKeyVerification(t *testing.T) {
	m := sftp.New().Manifest()
	hostKey := requireField(t, m.Config, "host_key")
	if hostKey.Type != plugin.FieldTextarea || !hostKey.Pin || hostKey.Secret || hostKey.Help == "" || hostKey.VisibleWhen != nil {
		t.Fatalf("host_key should be an always-shown pinned textarea with help: %+v", hostKey)
	}
	// Without a jump host the save check requires the pin; behind one, an
	// empty pin is trusted on the first connect instead.
	checker, ok := any(sftp.New()).(plugin.ConfigChecker)
	if !ok {
		t.Fatal("the plugin should check the host key on save")
	}
	errs, err := checker.CheckConfig(context.Background(), map[string]any{"host": "h"})
	if err != nil || len(errs) != 1 || errs[0].Field != "host_key" {
		t.Fatalf("saving without a host key = %v, %v; want a host_key error", errs, err)
	}
	jumpKey := requireField(t, m.Config, "jump_host_key")
	if !jumpKey.Required || !jumpKey.Pin || jumpKey.Probe == nil {
		t.Fatalf("jump_host_key should be a required, pinned, probed field: %+v", jumpKey)
	}
	if hostKey.Probe == nil || hostKey.Probe.Label == "" || len(hostKey.Probe.Target) == 0 {
		t.Fatalf("host_key should offer a trust-on-first-use probe: %+v", hostKey.Probe)
	}
	for _, group := range m.Config.Groups {
		for _, field := range group.Fields {
			if field.Key == "host_key_verification" {
				t.Fatal("host key verification can no longer be turned off")
			}
		}
	}
}

func requireField(t *testing.T, schema plugin.Schema, key string) plugin.Field {
	t.Helper()
	for _, group := range schema.Groups {
		for _, field := range group.Fields {
			if field.Key == key {
				return field
			}
		}
	}
	t.Fatalf("missing field %q", key)
	return plugin.Field{}
}
