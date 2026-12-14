package plugins

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// actionLabelsFile is read by the frontend's success-toast wording test, so
// a new or renamed action shows up there as a reviewed snapshot change.
var actionLabelsFile = filepath.Join("..", "web", "src", "panels", "shared", "testdata", "first-party-actions.json")

type actionLabel struct {
	Plugin      string            `json:"plugin"`
	ID          string            `json:"id"`
	Label       string            `json:"label"`
	Verb        string            `json:"verb,omitempty"`
	Noun        *plugin.Noun      `json:"noun,omitempty"`
	Target      string            `json:"target,omitempty"`
	SuccessText string            `json:"successText,omitempty"`
	ConfirmText string            `json:"confirmText,omitempty"`
	ConfirmOne  string            `json:"confirmTextOne,omitempty"`
	HasInput    bool              `json:"hasInput,omitempty"`
	Bulk        bool              `json:"bulk,omitempty"`
	Open        plugin.OpenTarget `json:"open,omitempty"`
	Panel       plugin.PanelType  `json:"panel,omitempty"`
}

func TestFirstPartyActionLabelsAreCurrent(t *testing.T) {
	var labels []actionLabel
	for _, p := range allTestPlugins(t) {
		proj := testProjection(t, p.Manifest().Name)
		for _, a := range proj.Actions {
			labels = append(labels, actionLabel{
				Plugin: proj.Name, ID: a.ID, Label: a.Label, Verb: a.Verb,
				Noun: a.Noun, Target: a.Target, SuccessText: a.SuccessText, Bulk: a.Bulk,
				ConfirmText: a.ConfirmText, ConfirmOne: a.ConfirmTextOne, HasInput: a.Input != nil && a.Input.HasFields(),
				Open: a.Open, Panel: a.Panel,
			})
		}
	}
	got, err := json.MarshalIndent(labels, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(actionLabelsFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(actionLabelsFile)
	if err != nil {
		t.Fatalf("read %s (run with UPDATE_GOLDEN=1 to create): %v", actionLabelsFile, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is stale; run with UPDATE_GOLDEN=1 and review the toast and confirm snapshots", actionLabelsFile)
	}
}
