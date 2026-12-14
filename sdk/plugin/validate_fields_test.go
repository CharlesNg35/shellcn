package plugin

import (
	"fmt"
	"slices"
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

func TestValidateRejectsAReversibleRouteThatIsNotCritical(t *testing.T) {
	noop := func(*RequestContext) (any, error) { return nil, nil }
	for name, tc := range map[string]struct {
		route Route
		bad   bool
	}{
		"plain":         {Route{ID: "p.x", Method: MethodPost, Path: "/x/{id}", Permission: "p.x", Risk: RiskDestructive, Reversible: true, Handle: noop}, true},
		"critical":      {Route{ID: "p.x", Method: MethodPost, Path: "/x/{id}", Permission: "p.x", Risk: RiskDestructive, Critical: true, Reversible: true, Handle: noop}, false},
		"critical when": {Route{ID: "p.x", Method: MethodPost, Path: "/x/{id}", Permission: "p.x", Risk: RiskDestructive, CriticalWhen: &Condition{AllOf: []Rule{{Field: "all", Op: OpEq, Value: true}}}, Input: &Schema{Groups: []Group{{Fields: []Field{{Key: "all", Type: FieldToggle}}}}}, Reversible: true, Handle: noop}, false},
	} {
		var got []string
		validateRoutes("p", []Route{tc.route}, func(format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
		reversible := slices.ContainsFunc(got, func(f string) bool { return strings.Contains(f, "reversible") })
		if reversible != tc.bad {
			t.Errorf("%s: findings = %v", name, got)
		}
	}
}
