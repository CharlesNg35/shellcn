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
