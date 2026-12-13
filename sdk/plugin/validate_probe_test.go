package plugin

import (
	"strings"
	"testing"
)

func TestValidateProbesRequiresNonSecretAuditTarget(t *testing.T) {
	schema := func(target ...string) Schema {
		return Schema{Groups: []Group{{Name: "g", Fields: []Field{
			{Key: "host", Type: FieldText},
			{Key: "password", Type: FieldPassword, Secret: true},
			{Key: "key", Type: FieldTextarea, Probe: &FieldProbe{Label: "Fetch", Target: target}},
		}}}}
	}
	cases := map[string]struct {
		target []string
		want   string
	}{
		"missing": {nil, "target fields"},
		"unknown": {[]string{"nope"}, "unknown field"},
		"secret":  {[]string{"password"}, "secret"},
		"valid":   {[]string{"host"}, ""},
	}
	for name, tc := range cases {
		var got []string
		validateProbes(schema(tc.target...), func(format string, _ ...any) { got = append(got, format) })
		switch {
		case tc.want == "" && len(got) != 0:
			t.Errorf("%s: findings = %v", name, got)
		case tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)):
			t.Errorf("%s: findings = %v, want one containing %q", name, got, tc.want)
		}
	}
}

func TestValidatePinFields(t *testing.T) {
	cases := map[string]struct {
		field Field
		want  string
	}{
		"text":     {Field{Key: "pin", Type: FieldText, Pin: true}, ""},
		"textarea": {Field{Key: "pin", Type: FieldTextarea, Pin: true}, ""},
		"secret":   {Field{Key: "pin", Type: FieldText, Secret: true, Pin: true}, "non-secret"},
		"toggle":   {Field{Key: "pin", Type: FieldToggle, Pin: true}, "non-secret text"},
	}
	for name, tc := range cases {
		var got []string
		validateFieldRules("config", tc.field.Key, tc.field, func(format string, _ ...any) { got = append(got, format) })
		switch {
		case tc.want == "" && len(got) != 0:
			t.Errorf("%s: findings = %v", name, got)
		case tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)):
			t.Errorf("%s: findings = %v, want one containing %q", name, got, tc.want)
		}
	}
	nested := Schema{Groups: []Group{{Name: "g", Fields: []Field{
		{Key: "tls", Type: FieldObject, Fields: []Field{{Key: "pin", Type: FieldText, Pin: true}}},
	}}}}
	var got []string
	validateProbes(nested, func(format string, _ ...any) { got = append(got, format) })
	if len(got) != 1 || !strings.Contains(got[0], "top-level") {
		t.Errorf("nested pin findings = %v", got)
	}
}

func TestValidateAdminOnlyFields(t *testing.T) {
	cases := map[string]struct {
		field Field
		bad   bool
	}{
		"text":       {Field{Key: "roots", Type: FieldTextarea, AdminOnly: true}, false},
		"secret":     {Field{Key: "roots", Type: FieldPassword, Secret: true, AdminOnly: true}, true},
		"credential": {Field{Key: "roots", Type: FieldCredentialRef, AdminOnly: true}, true},
		"toggle":     {Field{Key: "roots", Type: FieldToggle, AdminOnly: true}, true},
	}
	for name, tc := range cases {
		var got []string
		validateFieldRules("config", tc.field.Key, tc.field, func(format string, _ ...any) { got = append(got, format) })
		if bad := len(got) == 1 && strings.Contains(got[0], "admin-only"); bad != tc.bad || (!tc.bad && len(got) != 0) {
			t.Errorf("%s: findings = %v, want refused %v", name, got, tc.bad)
		}
	}
}
