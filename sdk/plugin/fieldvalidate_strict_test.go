package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func purgeSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Fields: []plugin.Field{
		{Key: "all", Type: plugin.FieldToggle},
		{Key: "selector", Type: plugin.FieldText},
		{Key: "keys", Type: plugin.FieldMultiSelect},
		{Key: "scope", Type: plugin.FieldObject, Fields: []plugin.Field{
			{Key: "kind", Type: plugin.FieldText},
		}},
	}}}}
}

// encoding/json binds a struct field to any key that folds to its name, so
// "ALL", "ſelector" (long s) or "Kind" (Kelvin sign) would reach the
// handler as all, selector or kind. Only an exact key may pass the gate.
func TestValidateSchemaRefusesKeysThatOnlyFoldToAField(t *testing.T) {
	var bound struct {
		Selector string `json:"selector"`
	}
	if err := json.Unmarshal([]byte(`{"ſelector":"*"}`), &bound); err != nil || bound.Selector != "*" {
		t.Fatalf("precondition: encoding/json no longer folds keys (%v, %q); revisit this test", err, bound.Selector)
	}
	bodies := map[string]string{
		"upper case":         `{"ALL":true}`,
		"mixed case":         `{"Selector":"*"}`,
		"upper selector":     `{"SELECTOR":"*"}`,
		"long s":             `{"ſelector":"*"}`,
		"kelvin sign nested": `{"scope":{"Kind":"all"}}`,
		"kelvin sign":        `{"Keys":["a"]}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			rc := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(body))
			err := rc.ValidateSchema(purgeSchema())
			if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(strings.ToLower(err.Error()), "unknown field") {
				t.Fatalf("%s: err = %v, want an unknown-field refusal", body, err)
			}
		})
	}
	rc := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(`{"all":true,"selector":"*","keys":["a"],"scope":{"kind":"all"}}`))
	if err := rc.ValidateSchema(purgeSchema()); err != nil {
		t.Fatalf("exact keys: %v", err)
	}
}

func TestValidateSchemaRefusesEmptyCompositesForScalars(t *testing.T) {
	refused := map[string]string{
		`{"all":[]}`:      "Must be true or false.",
		`{"all":{}}`:      "Must be true or false.",
		`{"selector":[]}`: "Must be text.",
		`{"selector":{}}`: "Must be text.",
		`{"keys":{}}`:     "Must be a list.",
	}
	for body, want := range refused {
		rc := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(body))
		err := rc.ValidateSchema(purgeSchema())
		if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", body, err, want)
		}
	}
	for _, body := range []string{`{"keys":[]}`, `{"selector":""}`, `{}`} {
		rc := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(body))
		if err := rc.ValidateSchema(purgeSchema()); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
}
