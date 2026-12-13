package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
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

func choiceSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Fields: []plugin.Field{
		{Key: "mode", Type: plugin.FieldSelect, Options: []plugin.Option{{Label: "A", Value: "a"}, {Label: "B", Value: "b"}}},
		{Key: "kind", Type: plugin.FieldRadio, Options: []plugin.Option{{Label: "X", Value: "x"}}},
		{Key: "ns", Type: plugin.FieldSelect, OptionsSource: &plugin.DataSource{RouteID: "x.namespaces"}},
		{Key: "dyn", Type: plugin.FieldMultiSelect, OptionsSource: &plugin.DataSource{RouteID: "x.namespaces"}},
	}}}}
}

func TestChoicesMustBeSingleValues(t *testing.T) {
	refused := map[string]string{
		`{"mode":[]}`:           "Must be a single value.",
		`{"mode":{}}`:           "Must be a single value.",
		`{"kind":{}}`:           "Must be a single value.",
		`{"mode":"c"}`:          "Invalid choice.",
		`{"ns":{"$ne":""}}`:     "Must be a single value.",
		`{"ns":[]}`:             "Must be a single value.",
		`{"dyn":[{"$gt":""}]}`:  "Each choice must be a single value.",
		`{"dyn":[["a"]]}`:       "Each choice must be a single value.",
		`{"dyn":{"$in":["a"]}}`: "Must be a list.",
	}
	for body, want := range refused {
		rc := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(body))
		err := rc.ValidateSchema(choiceSchema())
		if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", body, err, want)
		}
	}
	for _, body := range []string{`{"mode":"a"}`, `{"ns":"default"}`, `{"ns":5}`, `{"dyn":["a",1,true]}`, `{"dyn":[]}`, `{"mode":""}`} {
		rc := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(body))
		if err := rc.ValidateSchema(choiceSchema()); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestCheckChoiceChecksMembershipForDynamicOptions(t *testing.T) {
	live := []any{"default", "kube-system"}
	if err := plugin.CheckChoice("ns", "default", live); err != nil {
		t.Fatal(err)
	}
	if err := plugin.CheckChoice("dyn", []any{"default", "kube-system"}, live); err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{"prod", map[string]any{"$ne": ""}, []any{"default", "prod"}, nil} {
		err := plugin.CheckChoice("ns", v, live)
		if fe := plugin.FieldErrorsFrom(err); len(fe) != 1 || fe[0].Field != "ns" {
			t.Errorf("%v: %v", v, err)
		}
	}
}

func hiddenSchema() *plugin.Schema {
	adv := &plugin.Condition{AllOf: []plugin.Rule{{Field: "adv", Op: plugin.OpEq, Value: true}}}
	return &plugin.Schema{Groups: []plugin.Group{{Fields: []plugin.Field{
		{Key: "adv", Type: plugin.FieldToggle},
		{Key: "name", Type: plugin.FieldText},
		{Key: "hiddenText", Type: plugin.FieldText, VisibleWhen: adv},
		{Key: "hidden", Type: plugin.FieldObject, VisibleWhen: adv, Fields: []plugin.Field{
			{Key: "x", Type: plugin.FieldText},
		}},
		{Key: "opts", Type: plugin.FieldObject, Fields: []plugin.Field{
			{Key: "all", Type: plugin.FieldToggle},
			{Key: "inner", Type: plugin.FieldObject, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "all", Op: plugin.OpEq, Value: true}}}, Fields: []plugin.Field{
				{Key: "all", Type: plugin.FieldToggle},
			}},
		}},
		{Key: "big", Type: plugin.FieldNumber},
		{Key: "rows", Type: plugin.FieldArray, Item: &plugin.Field{Type: plugin.FieldObject, Fields: []plugin.Field{
			{Key: "all", Type: plugin.FieldToggle},
			{Key: "secret", Type: plugin.FieldText, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "all", Op: plugin.OpEq, Value: true}}}},
		}}},
		{Key: "cert", Type: plugin.FieldFile, VisibleWhen: adv},
	}}}}
}

// The request decides what is hidden, so a hidden field is still type- and
// key-checked, and its value never reaches the handler.
// A multipart field carries a nested value as JSON text, so the stripped
// values, not the raw form, are what Bind and the uploads see.
func TestHiddenFieldsAreStrippedFromMultipartForms(t *testing.T) {
	form := url.Values{
		"name":       {"n"},
		"hiddenText": {"smuggled"},
		"opts":       {`{"all":false,"inner":{"all":true}}`},
		"rows":       {`{"all":false,"secret":"s1"}`, `{"all":true,"secret":"s2"}`},
	}
	files := map[string][]plugin.UploadedFile{"cert": {{Field: "cert", Filename: "cert.pem"}}}
	rc := plugin.NewMultipartRequestContext(context.Background(), testUser(), nil, nil, nil, form, files)
	if err := rc.ValidateSchema(hiddenSchema()); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Name       string `json:"name"`
		HiddenText string `json:"hiddenText"`
		Opts       struct {
			Inner *struct{ All bool } `json:"inner"`
		} `json:"opts"`
		Rows []struct {
			Secret string `json:"secret"`
		} `json:"rows"`
	}
	if err := rc.Bind(&got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "n" || got.HiddenText != "" || got.Opts.Inner != nil {
		t.Errorf("hidden values reached Bind: %+v", got)
	}
	if len(got.Rows) != 2 || got.Rows[0].Secret != "" || got.Rows[1].Secret != "s2" {
		t.Errorf("array items were not stripped one by one: %+v", got.Rows)
	}
	if fields := rc.UploadFields(); len(fields) != 0 {
		t.Errorf("an upload for a hidden file field reached the handler: %v", fields)
	}
}

func TestHiddenFieldsAreCheckedAndStripped(t *testing.T) {
	refused := map[string]string{
		`{"hidden":{"ALL":true,"x":"a"}}`:              "Unknown field.",
		`{"hidden":{"x":5}}`:                           "Must be text.",
		`{"hiddenText":{"$ne":1}}`:                     "Must be text.",
		`{"opts":{"all":false,"inner":{"ALL":true}}}`:  "Unknown field.",
		`{"opts":{"all":false,"inner":{"all":"yes"}}}`: "Must be true or false.",
	}
	for body, want := range refused {
		rc := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(body))
		err := rc.ValidateSchema(hiddenSchema())
		if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", body, err, want)
		}
	}

	rc := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(
		`{"name":"n","hiddenText":"smuggled","hidden":{"x":"a"},"opts":{"all":false,"inner":{"all":true}},"big":9007199254740993}`))
	if err := rc.ValidateSchema(hiddenSchema()); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	dec := json.NewDecoder(strings.NewReader(string(rc.Body())))
	dec.UseNumber()
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["hiddenText"]; ok {
		t.Errorf("hidden text reached the handler: %s", rc.Body())
	}
	if _, ok := got["hidden"]; ok {
		t.Errorf("hidden object reached the handler: %s", rc.Body())
	}
	if opts := got["opts"].(map[string]any); opts["inner"] != nil {
		t.Errorf("hidden nested object reached the handler: %s", rc.Body())
	}
	if got["name"] != "n" || got["big"].(json.Number).String() != "9007199254740993" {
		t.Errorf("shown values changed: %s", rc.Body())
	}

	items := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(
		`{"rows":[{"all":false,"secret":"x"},{"all":true,"secret":"y"}]}`))
	if err := items.ValidateSchema(hiddenSchema()); err != nil {
		t.Fatal(err)
	}
	if body := string(items.Body()); strings.Contains(body, `"x"`) || !strings.Contains(body, `"y"`) {
		t.Errorf("array items were not stripped one by one: %s", body)
	}

	shown := plugin.NewRequestContext(context.Background(), testUser(), nil, nil, nil, []byte(`{"adv":true,"hiddenText":"kept"}`))
	if err := shown.ValidateSchema(hiddenSchema()); err != nil || !strings.Contains(string(shown.Body()), "kept") {
		t.Errorf("a shown field was stripped: %v %s", err, shown.Body())
	}
}
