package plugin

import (
	"strings"
	"testing"
)

func TestPortablePattern(t *testing.T) {
	ok := []string{`^[a-z]+$`, `^\d{1,3}(\.\d{1,3}){3}$`, `(?:ab)+`, `(?<name>x)`, `\bword\b`, `^[A-Za-z_][A-Za-z0-9_$]*$`, `\x41`, `^[A-Za-z0-9][A-Za-z0-9_.-]*$`, `^[^ \t\r\n\f\v/]+$`, `[\-a]`, `a\/b`, `^\w+\.\w+$`}
	for _, p := range ok {
		if err := portablePattern(p); err != nil {
			t.Errorf("%q rejected: %v", p, err)
		}
	}
	bad := []string{`(?i)abc`, `(?P<n>x)`, `\Aabc\z`, `\pL+`, `[[:alpha:]]`, `[a[:digit:]]`, `[^a[:space:]]`, `\x{41}`, `\Qa.b\E`, `(?<=a)b`, `(a)\1`, `([`, `^[^\s/]+$`, `\S+`, `a\-b`, `\a`, `\%`}
	for _, p := range bad {
		if err := portablePattern(p); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
}

func TestValidateFieldRules(t *testing.T) {
	var got []string
	add := func(format string, _ ...any) { got = append(got, format) }
	validateFieldRules("config", "x", Field{Key: "x", Validators: []Validator{{Type: ValidatorRegex, Value: `(?i)x`}}}, add)
	validateFieldRules("config", "y", Field{Key: "y", Validators: []Validator{{Type: ValidatorRegex, Value: 5}}}, add)
	validateFieldRules("config", "z", Field{Key: "z", OptionValue: "id"}, add)
	validateFieldRules("config", "w", Field{Key: "w", Probe: &FieldProbe{}}, add)
	if len(got) != 4 {
		t.Fatalf("findings = %v", got)
	}
}

func TestValidateRejectsNonDestructiveCriticalRoute(t *testing.T) {
	var got []string
	add := func(format string, _ ...any) { got = append(got, format) }
	validateRoutes("p", []Route{{
		ID: "p.x", Method: MethodPost, Path: "/x/{id}", Permission: "p.x", Risk: RiskWrite, Critical: true,
		Handle: func(*RequestContext) (any, error) { return nil, nil },
	}}, add)
	if len(got) != 1 || !strings.Contains(got[0], "critical") {
		t.Fatalf("findings = %v", got)
	}
}
