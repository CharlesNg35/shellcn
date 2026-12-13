package plugin

import (
	"errors"
	"reflect"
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
		{"last path parameter", byPath, ConfirmRequest{Params: map[string]string{"schema": "public", "table": "orders"}}, Confirmation{Required: true, Expected: "orders", Targets: []string{"orders"}}},
		{"declared parameter", byParam, ConfirmRequest{Params: map[string]string{"kind": "pods", "name": "web-1"}}, Confirmation{Required: true, Expected: "web-1", Targets: []string{"web-1"}}},
		{"connection", byConn, ConfirmRequest{Connection: "prod db"}, Confirmation{Required: true, Expected: "prod db", Targets: []string{"prod db"}}},
		{"scalar field", byField, ConfirmRequest{Input: map[string]any{"ids": "a,b,c"}}, Confirmation{Required: true, Expected: "a,b,c", Targets: []string{"a,b,c"}}},
		{"number field", byField, ConfirmRequest{Input: map[string]any{"ids": float64(101)}}, Confirmation{Required: true, Expected: "101", Targets: []string{"101"}}},
		{"one listed id", byField, ConfirmRequest{Input: map[string]any{"ids": []any{"vol-a"}}}, Confirmation{Required: true, Expected: "vol-a", Targets: []string{"vol-a"}}},
		{"several ids", byField, ConfirmRequest{Input: map[string]any{"ids": []any{"a", "b", float64(3)}, "cols": []any{"x"}}}, Confirmation{Required: true, Expected: "3", Count: 3, Targets: []string{"a", "b", "3"}}},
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
	} {
		var msgs []string
		validateConfirmTarget(tc.route, func(f string, _ ...any) { msgs = append(msgs, f) })
		got := strings.Join(msgs, "; ")
		if tc.want == "" && got != "" || tc.want != "" && !strings.Contains(got, tc.want) {
			t.Errorf("route %s: problems %q, want %q", tc.route.ID, got, tc.want)
		}
	}
}
