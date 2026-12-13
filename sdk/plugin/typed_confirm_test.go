package plugin

import (
	"encoding/json"
	"os"
	"testing"
)

func TestNeedsTypedConfirmMatchesSharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/typed_confirm_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string          `json:"name"`
		Action ProjectedAction `json:"action"`
		Input  map[string]any  `json:"input"`
		Typed  bool            `json:"typed"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no typed-confirm cases")
	}
	for _, c := range cases {
		if got := NeedsTypedConfirm(c.Action, c.Input); got != c.Typed {
			t.Errorf("%s: NeedsTypedConfirm = %v, want %v", c.Name, got, c.Typed)
		}
	}
}
