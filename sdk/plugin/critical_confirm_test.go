package plugin

import "testing"

func TestConfirmationForCountsOnlyOneListOfSeveralTargets(t *testing.T) {
	critical := Route{Critical: true}
	for _, tc := range []struct {
		name  string
		input map[string]any
		want  Confirmation
	}{
		{"single target", map[string]any{"name": "orders"}, Confirmation{Required: true}},
		{"one list of three", map[string]any{"ids": []any{"a", "b", float64(3)}}, Confirmation{Required: true, Count: 3}},
		{"typed list", map[string]any{"ids": []string{"a", "b"}}, Confirmation{Required: true, Count: 2}},
		{"one listed target", map[string]any{"ids": []any{"a"}}, Confirmation{Required: true}},
		{"two lists", map[string]any{"ids": []any{"a", "b"}, "tags": []any{"x", "y"}}, Confirmation{Required: true}},
		{"list of objects", map[string]any{"rows": []any{map[string]any{"id": 1}, map[string]any{"id": 2}}}, Confirmation{Required: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := critical.ConfirmationFor(tc.input); got != tc.want {
				t.Fatalf("ConfirmationFor = %+v, want %+v", got, tc.want)
			}
		})
	}
	if got := (Route{}).ConfirmationFor(map[string]any{"ids": []any{"a", "b"}}); got.Required {
		t.Fatalf("a route that is not critical needs %+v", got)
	}
}
