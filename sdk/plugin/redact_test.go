package plugin

import (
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
	got, err := RedactResult(secretRow{Name: "a", Password: "p", Auth: map[string]any{"token": "t", "user": "u"}}, []string{"password", "auth.token"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"name": "a", "password": RedactedValue, "auth": map[string]any{"token": RedactedValue, "user": "u"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("object = %#v", got)
	}

	page := Page[map[string]any]{Items: []map[string]any{{"name": "a", "password": "p"}, {"name": "b"}}}
	got, err = RedactResult(page, []string{"password"})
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
	if got, _ := RedactResult(same, nil); !reflect.DeepEqual(got, same) {
		t.Fatalf("no keys should leave the result untouched")
	}
}

func TestRedactedObjectDetailFieldNeedsRouteRedaction(t *testing.T) {
	noop := func(*RequestContext) (any, error) { return nil, nil }
	routes := map[string]Route{
		"p.get":    {ID: "p.get", Method: MethodGet, Handle: noop},
		"p.masked": {ID: "p.masked", Method: MethodGet, Redact: []string{"token"}, Handle: noop},
		"p.post":   {ID: "p.post", Method: MethodPost, Handle: noop},
	}
	panel := func(route, reveal string) Panel {
		return Panel{
			Key: "d", Type: PanelObjectDetail, Source: &DataSource{RouteID: route},
			Config: ObjectDetailConfig{Sections: []ObjectDetailSection{{Fields: []ObjectDetailField{{Key: "token", Redacted: true, Reveal: reveal}}}}},
		}
	}
	var got []string
	add := func(format string, args ...any) { got = append(got, format) }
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
	if len(got) != 0 {
		t.Fatalf("valid findings = %v", got)
	}
}
