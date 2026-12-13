package plugins

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestAllPluginProjectionsMarshal(t *testing.T) {
	for _, p := range allTestPlugins(t) {
		name := p.Manifest().Name
		t.Run(name, func(t *testing.T) {
			proj := plugintest.Projection(t, p)
			if proj.Name != name {
				t.Fatalf("projection name = %q, want %q", proj.Name, name)
			}
			if proj.SupportedTransports == nil || proj.Capabilities == nil {
				t.Fatalf("projection %q has nil required arrays", name)
			}
			for _, action := range proj.Actions {
				if action.Method == "" || action.Risk == "" {
					t.Fatalf("action %q did not resolve route method/risk", action.ID)
				}
				if (action.Open == plugin.OpenDock || action.Open == plugin.OpenDialog) && action.Panel == "" {
					t.Fatalf("action %q opens %q without a panel", action.ID, action.Open)
				}
				if action.Risk == plugin.RiskDestructive && !action.RequiresConfirm {
					t.Fatalf("destructive action %q must require confirmation", action.ID)
				}
			}
			if _, err := json.Marshal(proj); err != nil {
				t.Fatalf("projection does not marshal: %v", err)
			}
		})
	}
}

var stateLikeKey = regexp.MustCompile(`(?i)(state|status|health|phase|reachab)`)

// A status badge without severities renders every value as the same neutral
// pill, so "failed" and "running" look alike.
func TestStatusBadgesDeclareSeverities(t *testing.T) {
	for _, p := range allTestPlugins(t) {
		proj := plugintest.Projection(t, p)
		for _, r := range proj.Resources {
			for _, c := range r.Columns {
				if c.Type == plugin.ColumnBadge && stateLikeKey.MatchString(c.Key) && len(c.Severities) == 0 {
					t.Errorf("%s: %s column %q is a status badge without severities", proj.Name, r.Kind, c.Key)
				}
			}
			for _, tab := range r.Detail.Tabs {
				eachDetailField(tab, func(f plugin.ObjectDetailField) {
					if f.Type == plugin.ColumnBadge && stateLikeKey.MatchString(f.Key) && len(f.Severities) == 0 {
						t.Errorf("%s: %s detail field %q is a status badge without severities", proj.Name, r.Kind, f.Key)
					}
				})
			}
		}
	}
}

// Connection header actions sit in a compact bar next to the scope filters;
// an unlabelled coloured icon there reads as decoration.
func TestHeaderActionsShowTheirLabel(t *testing.T) {
	for _, p := range allTestPlugins(t) {
		proj := plugintest.Projection(t, p)
		byID := map[string]plugin.ProjectedAction{}
		for _, a := range proj.Actions {
			byID[a.ID] = a
		}
		for _, id := range proj.HeaderActions {
			if a := byID[id]; a.IconOnly || a.Label == "" {
				t.Errorf("%s: header action %q must show its label", proj.Name, id)
			}
		}
	}
}

// A privileged row action the renderer guards with a typed confirmation (kill
// a session or thread picked from a list) must name each row and say what to
// type, rather than fall back to an opaque row identity. Critical drops type
// the resource name, which is the default phrase.
func TestTypedRowActionsNameTheirTarget(t *testing.T) {
	for _, p := range allTestPlugins(t) {
		proj := plugintest.Projection(t, p)
		for _, a := range proj.Actions {
			if !a.Bulk || a.Critical || !plugin.NeedsTypedConfirm(a, nil) {
				continue
			}
			if a.Target == "" || a.ConfirmPhrase == "" {
				t.Errorf("%s: typed-confirm row action %q needs Target and ConfirmPhrase", proj.Name, a.ID)
			}
		}
	}
}

// A bulk action names what it acts on, so a selection reads "Remove 3
// containers" and its confirm text never falls back to "item(s)".
func TestBulkActionsDeclareTheirNoun(t *testing.T) {
	for _, p := range allTestPlugins(t) {
		proj := plugintest.Projection(t, p)
		for _, a := range proj.Actions {
			if !a.Bulk {
				continue
			}
			if a.Noun == nil {
				t.Errorf("%s: bulk action %q needs a Noun", proj.Name, a.ID)
			}
			if strings.Contains(a.ConfirmText, "(s)") {
				t.Errorf("%s: action %q confirm text %q hand-pluralises; declare a Noun and state the consequence", proj.Name, a.ID, a.ConfirmText)
			}
		}
	}
}

func eachDetailField(p plugin.Panel, fn func(plugin.ObjectDetailField)) {
	configs := []plugin.PanelConfig{p.Config}
	for _, v := range p.Variants {
		configs = append(configs, v.Config)
	}
	for _, cfg := range configs {
		switch c := cfg.(type) {
		case plugin.ObjectDetailConfig:
			for _, s := range c.Sections {
				for _, f := range s.Fields {
					fn(f)
				}
			}
		case plugin.DashboardConfig:
			for _, cell := range c.Cells {
				eachDetailField(cell, fn)
			}
		case plugin.SplitConfig:
			for _, sp := range c.Panels {
				eachDetailField(sp.Panel, fn)
			}
		}
	}
}
