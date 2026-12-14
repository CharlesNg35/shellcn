package plugin

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestConfirmationDerivesThePhraseFromTheRequest(t *testing.T) {
	byPath := Route{ID: "t.drop", Path: "/tables/{schema}/{table}", Critical: true}
	byField := Route{ID: "t.prune", Critical: true, ConfirmTarget: ConfirmField("ids")}
	byParam := Route{ID: "t.delete", Path: "/resources/{kind}/delete", Critical: true, ConfirmTarget: ConfirmParam("name")}
	byConn := Route{ID: "t.purge", Critical: true, ConfirmTarget: ConfirmConnection}
	for _, tc := range []struct {
		name  string
		route Route
		req   ConfirmRequest
		want  Confirmation
	}{
		{"last path parameter", byPath, ConfirmRequest{Params: map[string]string{"schema": "public", "table": "orders"}}, Confirmation{Required: true, Expected: "orders", Targets: []string{"orders"}, Context: []ConfirmContext{{"schema", "public", ""}, {"table", "orders", ContextTargetParam}}}},
		{"declared parameter", byParam, ConfirmRequest{Params: map[string]string{"kind": "pods", "name": "web-1"}}, Confirmation{Required: true, Expected: "web-1", Targets: []string{"web-1"}, Context: []ConfirmContext{{"kind", "pods", ""}, {"name", "web-1", ContextTargetParam}}}},
		{"connection", byConn, ConfirmRequest{Connection: "prod db"}, Confirmation{Required: true, Expected: "prod db", Targets: []string{"prod db"}}},
		{"scalar field", byField, ConfirmRequest{Input: map[string]any{"ids": "a,b,c"}}, Confirmation{Required: true, Expected: "a,b,c", Targets: []string{"a,b,c"}}},
		{"number field", byField, ConfirmRequest{Input: map[string]any{"ids": float64(101)}}, Confirmation{Required: true, Expected: "101", Targets: []string{"101"}}},
		{"one listed id", byField, ConfirmRequest{Input: map[string]any{"ids": []any{"vol-a"}}}, Confirmation{Required: true, Expected: "vol-a", Targets: []string{"vol-a"}}},
		{"several ids", byField, ConfirmRequest{Input: map[string]any{"ids": []any{"a", "b", float64(3)}}}, Confirmation{Required: true, Expected: "3", Count: 3, Targets: []string{"a", "b", "3"}}},
		{"typed list", byField, ConfirmRequest{Input: map[string]any{"ids": []string{"a", "b"}}}, Confirmation{Required: true, Expected: "2", Count: 2, Targets: []string{"a", "b"}}},
		{"one object", byField, ConfirmRequest{Input: map[string]any{"ids": []any{map[string]any{"id": "a"}}}}, Confirmation{Required: true, Expected: "1", Count: 1}},
		{"objects", byField, ConfirmRequest{Input: map[string]any{"ids": []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}}}, Confirmation{Required: true, Expected: "2", Count: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.route.ConfirmationFor(tc.req)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ConfirmationFor = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
	if got, err := (Route{Path: "/x/{id}"}).ConfirmationFor(ConfirmRequest{Params: map[string]string{"id": "a"}}); err != nil || got.Required {
		t.Fatalf("a route that is not critical needs %+v (%v)", got, err)
	}
}

func TestConfirmationRefusesATargetItCannotName(t *testing.T) {
	byField := Route{ID: "t.prune", Critical: true, ConfirmTarget: ConfirmField("ids")}
	for name, input := range map[string]map[string]any{
		"missing":    {},
		"empty":      {"ids": " "},
		"empty list": {"ids": []any{}},
		"boolean":    {"ids": true},
		"object":     {"ids": map[string]any{"a": 1}},
	} {
		if _, err := byField.ConfirmationFor(ConfirmRequest{Input: input}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: err = %v, want ErrInvalidInput", name, err)
		}
	}
	byPath := Route{ID: "t.drop", Path: "/tables/{table}", Critical: true}
	if _, err := byPath.ConfirmationFor(ConfirmRequest{Params: map[string]string{}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("no path value: %v", err)
	}
	if _, err := (Route{ID: "t.purge", Critical: true, ConfirmTarget: ConfirmConnection}).ConfirmationFor(ConfirmRequest{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("no connection name: %v", err)
	}
}

// The probes of the security review: nothing but the exact phrase confirms.
func TestOnlyTheExpectedPhraseConfirms(t *testing.T) {
	need := Confirmation{Required: true, Expected: "pre-upgrade"}
	for _, typed := range []string{"", "x", "\u200b", "pre-upgrade\u200bx", "Pre-Upgrade", "pre", "a\nb", "3"} {
		if need.Matches(typed) {
			t.Errorf("%q confirmed %q", typed, need.Expected)
		}
	}
	for _, typed := range []string{"pre-upgrade", "  pre-upgrade ", "pre\u200b-upgrade", "\u202apre-upgrade\u202c"} {
		if !need.Matches(typed) {
			t.Errorf("%q did not confirm %q", typed, need.Expected)
		}
	}
	composed := Confirmation{Required: true, Expected: "caf\u00e9"}
	if !composed.Matches("cafe\u0301") {
		t.Fatal("a decomposed \u00e9 does not match its composed form")
	}
	if (Confirmation{Required: true, Expected: "\u200b"}).Matches("") {
		t.Fatal("an expected phrase that cleans to nothing must never match")
	}
}

func TestCriticalRoutesMustNameTheirConfirmTarget(t *testing.T) {
	text := &Schema{Groups: []Group{{Fields: []Field{
		{Key: "name", Type: FieldText},
		{Key: "force", Type: FieldToggle},
		{Key: "token", Type: FieldPassword},
		{Key: "ids", Type: FieldArray, Item: &Field{Type: FieldText}},
	}}}}
	for _, tc := range []struct {
		route Route
		want  string
	}{
		{Route{ID: "a", Path: "/prune", Critical: true}, "declare ConfirmTarget"},
		{Route{ID: "b", Critical: true, ConfirmTarget: ConfirmTarget{Param: "x", Connection: true}}, "exactly one"},
		{Route{ID: "c", Critical: true, Input: text, ConfirmTarget: ConfirmField("missing")}, "not a top-level input field"},
		{Route{ID: "d", Critical: true, Input: text, ConfirmTarget: ConfirmField("force")}, "must be text"},
		{Route{ID: "e", Critical: true, Input: text, ConfirmTarget: ConfirmField("token")}, "must be text"},
		{Route{ID: "f", Path: "/x/{id}", ConfirmTarget: ConfirmParam("id")}, "not critical"},
		{Route{ID: "g", Path: "/x/{id}", Critical: true}, ""},
		{Route{ID: "h", Critical: true, Input: text, ConfirmTarget: ConfirmField("ids")}, ""},
		{Route{ID: "i", Critical: true, ConfirmTarget: ConfirmConnection}, ""},
		{Route{ID: "j", Critical: true, ConfirmTarget: ConfirmField("names")}, "needs an input schema"},
		{Route{ID: "k", Critical: true, ConfirmTarget: ConfirmField(PreviewIDsKey)}, ""},
	} {
		var msgs []string
		validateConfirmTarget(tc.route, func(f string, _ ...any) { msgs = append(msgs, f) })
		got := strings.Join(msgs, "; ")
		if tc.want == "" && got != "" || tc.want != "" && !strings.Contains(got, tc.want) {
			t.Errorf("route %s: problems %q, want %q", tc.route.ID, got, tc.want)
		}
	}
}

func TestAFieldTargetIsReadOnlyFromItsExactKey(t *testing.T) {
	schemaless := Route{ID: "p", Path: "/prune", Critical: true, ConfirmTarget: ConfirmField("ids")}
	declared := Route{ID: "q", Path: "/sweep", Critical: true, ConfirmTarget: ConfirmField("ids"), Input: &Schema{Groups: []Group{{Fields: []Field{
		{Key: "ids", Type: FieldArray, Item: &Field{Type: FieldText}},
		{Key: "note", Type: FieldText},
	}}}}}
	for _, tc := range []struct {
		route Route
		body  map[string]any
		ok    bool
	}{
		{schemaless, map[string]any{"ids": []any{"a"}, "IDS": []any{"a", "b", "c"}}, false},
		{schemaless, map[string]any{"ids": []any{"a"}, "Ids": []any{"b"}}, false},
		{schemaless, map[string]any{"ids": []any{"a"}, "other": []any{"b"}}, false},
		{schemaless, map[string]any{"ids": []any{"a"}}, true},
		{declared, map[string]any{"ids": []any{"a"}, "IDs": []any{"b"}}, false},
		{declared, map[string]any{"ids": []any{"a"}, "note": "x"}, true},
	} {
		need, err := tc.route.ConfirmationFor(ConfirmRequest{Input: tc.body})
		if tc.ok != (err == nil) {
			t.Errorf("%s %v: err %v, want ok=%v", tc.route.ID, tc.body, err, tc.ok)
		}
		if err != nil && !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s %v: err %v, want ErrInvalidInput", tc.route.ID, tc.body, err)
		}
		if tc.ok && need.Expected != "a" {
			t.Errorf("%s %v: expected %q", tc.route.ID, tc.body, need.Expected)
		}
	}
}

func TestATargetOfOnlyFormatCharactersCannotBeConfirmed(t *testing.T) {
	r := Route{ID: "d", Path: "/drop/{name}", Critical: true}
	for _, name := range []string{"\u200b", "\u200b\u200c", " \u00ad "} {
		if _, err := r.ConfirmationFor(ConfirmRequest{Params: map[string]string{"name": name}}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("name %q: err %v, want ErrInvalidInput", name, err)
		}
	}
	list := Route{ID: "p", Path: "/prune", Critical: true, ConfirmTarget: ConfirmField("ids")}
	if _, err := list.ConfirmationFor(ConfirmRequest{Input: map[string]any{"ids": []any{"\u200b"}}}); err == nil {
		t.Error("a one-item list of an invisible name was confirmable")
	}
}

func TestConfirmationShowsOnlyWhatTheRouteDeclares(t *testing.T) {
	sent := map[string]string{"table": "users", "schema": "audit", "uid": "7", "password": "hunter2", "blank": " "}
	r := Route{ID: "t", Path: "/tables/{schema}/{table}", Critical: true}
	need, err := r.ConfirmationFor(ConfirmRequest{Params: sent})
	if err != nil {
		t.Fatal(err)
	}
	if want := []ConfirmContext{{"schema", "audit", ""}, {"table", "users", ContextTargetParam}}; !slices.Equal(need.Context, want) || need.Expected != "users" {
		t.Fatalf("context %v expected %q, want %v and users", need.Context, need.Expected, want)
	}

	k := Route{ID: "k", Path: "/resources/{kind}/delete", Critical: true, ConfirmTarget: ConfirmParam("name"), Input: &Schema{Groups: []Group{{Fields: []Field{
		{Key: "mode", Type: FieldSelect},
		{Key: "token", Type: FieldPassword},
		{Key: "apiKey", Type: FieldText, Secret: true},
		{Key: "force", Type: FieldToggle},
	}}}}}
	need, err = k.ConfirmationFor(ConfirmRequest{
		Params: map[string]string{"kind": "pods", "name": "web-1", "password": "hunter2"},
		Input:  map[string]any{"mode": "graceful", "token": "t0k", "apiKey": "k3y", "force": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []ConfirmContext{{"kind", "pods", ""}, {"name", "web-1", ContextTargetParam}, {"mode", "graceful", ""}}; !slices.Equal(need.Context, want) {
		t.Fatalf("context %v, want %v", need.Context, want)
	}
}

func TestTheHeldPromptMarksOnlyTheTargetEntry(t *testing.T) {
	restore := Route{ID: "r", Path: "/nodes/{node}/qemu", Critical: true, ConfirmTarget: ConfirmField("vmid"), Input: &Schema{Groups: []Group{{Fields: []Field{
		{Key: "archive", Type: FieldText},
		{Key: "vmid", Type: FieldNumber},
	}}}}}
	need, err := restore.ConfirmationFor(ConfirmRequest{Params: map[string]string{"node": "pve"}, Input: map[string]any{"archive": "pve", "vmid": 104}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []ConfirmContext{{"node", "pve", ""}, {"archive", "pve", ""}, {"vmid", "104", ContextTargetField}}; !slices.Equal(need.Context, want) {
		t.Fatalf("context %v, want %v", need.Context, want)
	}
	byNode := Route{ID: "n", Path: "/nodes/{node}/qemu/{vmid}", Critical: true, ConfirmTarget: ConfirmParam("node")}
	need, err = byNode.ConfirmationFor(ConfirmRequest{Params: map[string]string{"node": "pve", "vmid": "pve"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []ConfirmContext{{"node", "pve", ContextTargetParam}, {"vmid", "pve", ""}}; !slices.Equal(need.Context, want) {
		t.Fatalf("an entry that only shares the phrase's value is not the target: %v", need.Context)
	}
}
