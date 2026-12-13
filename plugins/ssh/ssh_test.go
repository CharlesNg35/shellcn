package ssh_test

import (
	"context"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/plugins/ssh"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestManifestValidates(t *testing.T) {
	p := ssh.New()
	if err := plugin.Validate(p.Manifest(), p.Routes()); err != nil {
		t.Fatalf("ssh manifest invalid: %v", err)
	}
}

func TestManifestExposesTerminalAndFiles(t *testing.T) {
	m := ssh.New().Manifest()
	if len(m.Tabs) != 4 || m.Tabs[3].Key != "tunnels" || m.Tabs[3].Source.RouteID != "ssh.tunnel.list" {
		t.Fatalf("tabs: got %d, want terminal, files, snippets and tunnels", len(m.Tabs))
	}
	if m.Tabs[0].Key != "terminal" || m.Tabs[0].Type != plugin.PanelTerminal || m.Tabs[0].Source.RouteID != "ssh.shell" {
		t.Fatalf("terminal tab not wired to ssh.shell: %+v", m.Tabs[0])
	}
	if cfg, ok := m.Tabs[0].Config.(plugin.TerminalConfig); !ok || !cfg.Zoom || !cfg.Search {
		t.Fatalf("terminal config missing search/zoom support: %#v", m.Tabs[0].Config)
	}
	if cfg := m.Tabs[0].Config.(plugin.TerminalConfig); cfg.Snippets == nil || cfg.Snippets.ListRouteID != "ssh.snippet.list" || cfg.Snippets.RunRouteID != "ssh.snippet.run" {
		t.Fatalf("terminal snippet palette not wired to the snippet routes: %#v", cfg.Snippets)
	}
	files := m.Tabs[1]
	if files.Type != plugin.PanelFileBrowser {
		t.Fatalf("files tab panel: got %q", files.Type)
	}
	fb, ok := files.Config.(plugin.FileBrowserConfig)
	if !ok || fb.Routes.Read == "" || fb.Routes.Download == "" || fb.Upload.RouteID == "" ||
		fb.Routes.Mkdir == "" || fb.Routes.Rename == "" || fb.Routes.Delete == "" ||
		fb.Routes.Move == "" || fb.Routes.Copy == "" ||
		fb.Routes.Chmod == "" || fb.Routes.Archive == "" {
		t.Fatalf("files config missing route ids: %#v", files.Config)
	}
	if len(m.Recording) != 1 || m.Recording[0].Class != plugin.RecordingTerminal {
		t.Fatalf("ssh should declare terminal recording: %+v", m.Recording)
	}
	if m.Tabs[2].Type != plugin.PanelTable || m.Tabs[2].Source.RouteID != "ssh.snippet.list" {
		t.Fatalf("snippets tab not wired to table/list route: %+v", m.Tabs[2])
	}
	if cfg, ok := m.Tabs[2].Config.(plugin.TableConfig); !ok || cfg.EmptyText == "" {
		t.Fatalf("snippets table should declare an empty state: %#v", m.Tabs[2].Config)
	}
	// Web tunnels are served on the proxy origin; no route binds or releases
	// a listener on the gateway, which a browser could not use and would
	// expose the server's network to anyone reaching the gateway.
	risks := map[string]plugin.RiskLevel{}
	for _, route := range ssh.New().Routes() {
		if route.ID == "ssh.tunnel.close" || strings.Contains(route.ID, "listen") {
			t.Fatalf("ssh should not expose a gateway-listener tunnel route %q", route.ID)
		}
		risks[route.ID] = route.Risk
	}
	if risks["ssh.tunnel.open"] != plugin.RiskPrivileged || risks["ssh.tunnel.create"] != plugin.RiskWrite {
		t.Fatalf("tunnel routes should be privileged to open and a write to create: %v", risks)
	}
}

func TestManifestRunsSnippetsInVisibleTerminal(t *testing.T) {
	m := ssh.New().Manifest()
	var run plugin.Action
	for _, action := range m.Actions {
		if action.ID == "ssh.snippet.run" {
			run = action
			break
		}
	}
	if run.Params["id"] != "${record.id}" {
		t.Fatalf("snippet run should use row data, not a fake resource identity: %+v", run.Params)
	}
	if run.OnSuccess == nil || run.OnSuccess.SelectTab != "terminal" || len(run.OnSuccess.Effects) != 1 {
		t.Fatalf("snippet run should target the terminal on success: %+v", run.OnSuccess)
	}
	effect := run.OnSuccess.Effects[0]
	if effect.Type != plugin.ActionEffectTerminalInput || effect.TerminalInput == nil {
		t.Fatalf("snippet run effect = %+v", effect)
	}
	input := effect.TerminalInput
	if input.Tab != "terminal" || input.ResultField != "command" || !input.AppendNewline {
		t.Fatalf("snippet terminal input = %+v", input)
	}
}

func TestManifestSurfacesHostKeyVerification(t *testing.T) {
	m := ssh.New().Manifest()
	hostKey := requireField(t, m.Config, "host_key")
	if hostKey.Type != plugin.FieldTextarea || !hostKey.Pin || hostKey.Secret || hostKey.Help == "" || hostKey.VisibleWhen != nil {
		t.Fatalf("host_key should be an always-shown pinned textarea with help: %+v", hostKey)
	}
	// Without a jump host the save check requires the pin; behind one, an
	// empty pin is trusted on the first connect instead.
	checker, ok := any(ssh.New()).(plugin.ConfigChecker)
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
