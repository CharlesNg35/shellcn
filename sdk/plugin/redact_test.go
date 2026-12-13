package plugin

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestRedactResultObjectPageAndPaths(t *testing.T) {
	type secretRow struct {
		Name     string         `json:"name"`
		Password string         `json:"password"`
		Auth     map[string]any `json:"auth"`
	}
	got, err := RedactResult(secretRow{Name: "a", Password: "p", Auth: map[string]any{"token": "t", "user": "u"}}, Redaction{Paths: []string{"password", "auth.token"}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"name": "a", "password": RedactedValue, "auth": map[string]any{"token": RedactedValue, "user": "u"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("object = %#v", got)
	}

	page := Page[map[string]any]{Items: []map[string]any{{"name": "a", "password": "p"}, {"name": "b"}}}
	got, err = RedactResult(page, Redaction{Paths: []string{"password"}})
	if err != nil {
		t.Fatal(err)
	}
	items := got.(map[string]any)["items"].([]any)
	if items[0].(map[string]any)["password"] != RedactedValue {
		t.Fatalf("page item not redacted: %#v", items[0])
	}
	if _, ok := items[1].(map[string]any)["password"]; ok {
		t.Fatalf("absent key was added: %#v", items[1])
	}

	same := map[string]any{"password": "p"}
	if got, _ := RedactResult(same, Redaction{}); !reflect.DeepEqual(got, same) {
		t.Fatalf("no keys should leave the result untouched")
	}
}

func TestRedactedObjectDetailFieldNeedsRouteRedaction(t *testing.T) {
	noop := func(*RequestContext) (any, error) { return nil, nil }
	routes := map[string]Route{
		"p.get":    {ID: "p.get", Method: MethodGet, Handle: noop},
		"p.masked": {ID: "p.masked", Method: MethodGet, Redact: []string{"token"}, Handle: noop},
		"p.post":   {ID: "p.post", Method: MethodPost, Handle: noop},
		"p.reveal": {ID: "p.reveal", Method: MethodGet, Risk: RiskPrivileged, RevealsSecret: true, Handle: noop},
	}
	panel := func(route, reveal string) Panel {
		return Panel{
			Key: "d", Type: PanelObjectDetail, Source: &DataSource{RouteID: route},
			Config: ObjectDetailConfig{Sections: []ObjectDetailSection{{Fields: []ObjectDetailField{{Key: "token", Redacted: true, Reveal: reveal}}}}},
		}
	}
	var got []string
	add := func(format string, _ ...any) { got = append(got, format) }
	checkRedactedFields("t", panel("p.get", ""), routes, add)
	if len(got) != 1 || !strings.Contains(got[0], "Redact") {
		t.Fatalf("unmasked source findings = %v", got)
	}
	got = nil
	checkRedactedFields("t", panel("p.masked", "p.post"), routes, add)
	if len(got) != 1 || !strings.Contains(got[0], "reveal") {
		t.Fatalf("bad reveal findings = %v", got)
	}
	got = nil
	checkRedactedFields("t", panel("p.masked", "p.get"), routes, add)
	if len(got) != 1 || !strings.Contains(got[0], "RevealsSecret") {
		t.Fatalf("plain GET reveal findings = %v", got)
	}
	got = nil
	checkRedactedFields("t", panel("p.masked", "p.reveal"), routes, add)
	if len(got) != 0 {
		t.Fatalf("valid findings = %v", got)
	}
}

func TestRedactResultTraversesNestedLists(t *testing.T) {
	doc := map[string]any{
		"name": "vm",
		"nics": []any{
			map[string]any{"mac": "a", "auth": map[string]any{"psk": "x"}},
			map[string]any{"mac": "b", "auth": map[string]any{"psk": "y"}},
		},
		"items": []any{map[string]any{"nics": []any{map[string]any{"auth": map[string]any{"psk": "z"}}}}},
	}
	got, err := RedactResult(doc, Redaction{Paths: []string{"nics.auth.psk"}})
	if err != nil {
		t.Fatal(err)
	}
	m := got.(map[string]any)
	for _, nic := range m["nics"].([]any) {
		if psk := nic.(map[string]any)["auth"].(map[string]any)["psk"]; psk != RedactedValue {
			t.Fatalf("nested list psk = %v", psk)
		}
	}
	item := m["items"].([]any)[0].(map[string]any)
	if psk := item["nics"].([]any)[0].(map[string]any)["auth"].(map[string]any)["psk"]; psk != RedactedValue {
		t.Fatalf("page item psk = %v", psk)
	}
}

func TestValidateRedactionContract(t *testing.T) {
	noop := func(*RequestContext) (any, error) { return nil, nil }
	cases := map[string]struct {
		route Route
		want  string
	}{
		"stream":          {Route{ID: "s", Method: MethodWS, Redact: []string{"k"}}, "stream"},
		"bracket path":    {Route{ID: "b", Method: MethodGet, Redact: []string{"nics[0].psk"}, Handle: noop}, "dot-separated"},
		"empty segment":   {Route{ID: "e", Method: MethodGet, Redact: []string{"a..b"}, Handle: noop}, "dot-separated"},
		"safe reveal":     {Route{ID: "r", Method: MethodGet, Risk: RiskSafe, RevealsSecret: true, Handle: noop}, "privileged"},
		"post reveal":     {Route{ID: "p", Method: MethodPost, Risk: RiskPrivileged, RevealsSecret: true, Handle: noop}, "GET"},
		"nested path":     {Route{ID: "n", Method: MethodGet, Redact: []string{"auth.token"}, Handle: noop}, ""},
		"privileged read": {Route{ID: "v", Method: MethodGet, Risk: RiskPrivileged, RevealsSecret: true, Handle: noop}, ""},
	}
	for name, tc := range cases {
		var got []string
		validateRedaction(tc.route, func(format string, _ ...any) { got = append(got, format) })
		switch {
		case tc.want == "" && len(got) != 0:
			t.Errorf("%s: findings = %v", name, got)
		case tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)):
			t.Errorf("%s: findings = %v, want one containing %q", name, got, tc.want)
		}
	}
}

func TestRedactingRouteCannotFeedEditablePanels(t *testing.T) {
	routes := map[string]Route{"p.masked": {ID: "p.masked", Method: MethodGet, Redact: []string{"token"}}}
	src := &DataSource{RouteID: "p.masked"}
	cases := map[string]struct {
		typ    PanelType
		config PanelConfig
		ok     bool
	}{
		"object detail":  {PanelObjectDetail, ObjectDetailConfig{}, true},
		"read-only grid": {PanelTable, TableConfig{}, true},
		"editable grid":  {PanelTable, TableConfig{Editable: true}, false},
		"insert grid":    {PanelTable, TableConfig{Insert: &DataSource{RouteID: "x"}}, false},
		"form":           {PanelForm, FormPanelConfig{}, false},
		"code editor":    {PanelCodeEditor, nil, false},
		"kv":             {PanelKV, nil, false},
	}
	for name, tc := range cases {
		var got []string
		checkRedactedSource("t", tc.typ, tc.config, src, routes, func(format string, _ ...any) { got = append(got, format) })
		if tc.ok != (len(got) == 0) {
			t.Errorf("%s: findings = %v", name, got)
		}
	}
}

func TestActionPanelsCannotEditRedactedSources(t *testing.T) {
	routes := map[string]Route{
		"p.masked": {ID: "p.masked", Method: MethodGet, Redact: []string{"token"}},
		"p.plain":  {ID: "p.plain", Method: MethodPost},
	}
	actions := []Action{
		{ID: "edit", RouteID: "p.masked", Open: OpenDock, Panel: PanelForm},
		{ID: "view", RouteID: "p.masked", Open: OpenDialog, Panel: PanelObjectDetail},
		{ID: "then", RouteID: "p.plain", OnSuccess: &ActionSuccess{Effects: []ActionEffect{{
			Type:      ActionEffectOpenPanel,
			OpenPanel: &OpenPanelEffect{Open: OpenDock, Panel: PanelCodeEditor, Source: &DataSource{RouteID: "p.masked"}},
		}}}},
	}
	var got []string
	checkActionRedaction(actions, routes, func(format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
	if len(got) != 2 || !strings.Contains(got[0], `"edit"`) || !strings.Contains(got[1], `"then"`) {
		t.Fatalf("findings = %v, want the editable dock panel and the onSuccess panel", got)
	}
}

func TestRedactResultLeavesUnsetValuesAlone(t *testing.T) {
	got, err := RedactResult(map[string]any{"password": nil, "secret": "", "token": "t"}, Redaction{Paths: []string{"password", "secret", "token"}})
	if err != nil {
		t.Fatal(err)
	}
	m := got.(map[string]any)
	if m["password"] != nil || m["secret"] != "" || m["token"] != RedactedValue {
		t.Fatalf("redacted = %#v, want null and empty kept and token masked", m)
	}
}
