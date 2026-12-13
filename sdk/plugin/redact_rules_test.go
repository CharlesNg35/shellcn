package plugin

import (
	"strings"
	"testing"
)

func TestRedactResultKeyPatterns(t *testing.T) {
	doc := map[string]any{"config": map[string]any{
		"ldap_password": "p", "KEYSTORE_Password": "k", "api_token": "t", "port": 9042, "empty_password": "",
		"app/db/password": "kv", "spring.datasource.password": "dotted", "passwordless": "x",
	}}
	got, err := RedactResult(doc, Redaction{Paths: []string{"config.*password*", "config.*token"}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := got.(map[string]any)["config"].(map[string]any)
	for _, k := range []string{"ldap_password", "KEYSTORE_Password", "api_token", "app/db/password", "spring.datasource.password", "passwordless"} {
		if cfg[k] != RedactedValue {
			t.Errorf("%s = %v, want masked", k, cfg[k])
		}
	}
	if cfg["port"] != float64(9042) || cfg["empty_password"] != "" {
		t.Errorf("unmatched or unset values changed: %#v", cfg)
	}
}

func TestRedactResultRowConditional(t *testing.T) {
	page := map[string]any{"items": []any{
		map[string]any{"name": "ldap_bind_password", "value": "hunter2"},
		map[string]any{"name": "cluster_name", "value": "prod"},
		map[string]any{"name": "token", "value": "abc", "sensitive": true},
		map[string]any{"name": "DB_PASSWORD", "value": "s3cret"},
		map[string]any{"name": "Password", "value": "s4cret"},
	}}
	rules := Redaction{When: []RedactWhen{
		{Field: "value", When: Condition{AnyOf: []Rule{{Field: "name", Op: OpContains, Value: "password"}, {Field: "sensitive", Op: OpEq, Value: true}}}},
	}}
	got, err := RedactResult(page, rules)
	if err != nil {
		t.Fatal(err)
	}
	items := got.(map[string]any)["items"].([]any)
	want := []any{RedactedValue, "prod", RedactedValue, RedactedValue, RedactedValue}
	for i, item := range items {
		if v := item.(map[string]any)["value"]; v != want[i] {
			t.Errorf("row %d value = %v, want %v", i, v, want[i])
		}
	}
	if !EchoesRedactedValue([]byte(`{"name":"cluster_name","value":"********"}`), rules) {
		t.Error("a write echoing the mask into a conditional field must be refused")
	}
	if rules.alwaysCovers("value") {
		t.Error("a conditional rule must not count as always redacting its field")
	}
	if !(Redaction{Paths: []string{"*token*"}}).alwaysCovers("api_token") {
		t.Error("an unconditional glob must count")
	}
}

func TestRedactPlainPathsIgnoreCase(t *testing.T) {
	doc := map[string]any{"Auth": map[string]any{"Password": "p", "PASSWORD": "q", "user": "u"}}
	got, err := RedactResult(doc, Redaction{Paths: []string{"auth.password"}})
	if err != nil {
		t.Fatal(err)
	}
	auth := got.(map[string]any)["Auth"].(map[string]any)
	if auth["Password"] != RedactedValue || auth["PASSWORD"] != RedactedValue || auth["user"] != "u" {
		t.Fatalf("auth = %v", auth)
	}
	if !EchoesRedactedValue([]byte(`{"AUTH":{"Password":"********"}}`), Redaction{Paths: []string{"auth.password"}}) {
		t.Error("an echoed mask under a differently cased key must be refused")
	}
}

func TestMatchKeyGlob(t *testing.T) {
	cases := []struct {
		pattern, key string
		want         bool
	}{
		{"*password*", "app/db/password", true},
		{"*password*", "PASSWORD", true},
		{"*password", "password_hint", false},
		{"db_?ass", "db_pass", true},
		{"db_?ass", "db_ass", false},
		{"a*b*c", "a/x/b.y/c", true},
		{"a*b*c", "a/x/b.y/d", false},
		{"**", "", true},
		{"token", "Token", true},
	}
	for _, tc := range cases {
		if got := matchKey(tc.pattern, tc.key); got != tc.want {
			t.Errorf("matchKey(%q, %q) = %v, want %v", tc.pattern, tc.key, got, tc.want)
		}
	}
}

func TestValidateRedactionRules(t *testing.T) {
	noop := func(*RequestContext) (any, error) { return nil, nil }
	cases := map[string]struct {
		route Route
		want  string
	}{
		"glob last":      {Route{ID: "g", Method: MethodGet, Redact: []string{"config.*password*"}, Handle: noop}, ""},
		"glob not last":  {Route{ID: "g", Method: MethodGet, Redact: []string{"*.password"}, Handle: noop}, "dot-separated"},
		"bad glob":       {Route{ID: "g", Method: MethodGet, Redact: []string{"config.[pass]"}, Handle: noop}, "dot-separated"},
		"conditional":    {Route{ID: "c", Method: MethodGet, RedactWhen: []RedactWhen{{Field: "value", When: Condition{AllOf: []Rule{{Field: "sensitive", Op: OpEq, Value: true}}}}}, Handle: noop}, ""},
		"no field":       {Route{ID: "c", Method: MethodGet, RedactWhen: []RedactWhen{{When: Condition{AllOf: []Rule{{Field: "s", Op: OpEq, Value: true}}}}}, Handle: noop}, "must name the field"},
		"no condition":   {Route{ID: "c", Method: MethodGet, RedactWhen: []RedactWhen{{Field: "value"}}, Handle: noop}, "needs a condition"},
		"conditional ws": {Route{ID: "c", Method: MethodWS, RedactWhen: []RedactWhen{{Field: "v", When: Condition{AllOf: []Rule{{Field: "s", Op: OpEq, Value: true}}}}}}, "stream"},
		"bad rule path":  {Route{ID: "c", Method: MethodGet, RedactWhen: []RedactWhen{{Path: "a..b", Field: "v", When: Condition{AllOf: []Rule{{Field: "s", Op: OpEq, Value: true}}}}}, Handle: noop}, "path"},
	}
	for name, tc := range cases {
		var got []string
		validateRedaction(tc.route, func(format string, _ ...any) { got = append(got, format) })
		joined := strings.Join(got, "\n")
		if tc.want == "" && len(got) > 0 {
			t.Errorf("%s: unexpected %v", name, got)
		}
		if tc.want != "" && !strings.Contains(joined, tc.want) {
			t.Errorf("%s: %v does not mention %q", name, got, tc.want)
		}
	}
}
