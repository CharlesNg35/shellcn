package plugin

import (
	"reflect"
	"testing"
)

func TestRequestValues(t *testing.T) {
	schema := &Schema{Groups: []Group{{Name: "g", Fields: []Field{
		{Key: "dry_run", Type: FieldToggle},
		{Key: "mode", Type: FieldSelect, Default: "hard"},
		{Key: "labels", Type: FieldMap, Default: map[string]any{"ns": "${resource.namespace}"}},
		{Key: "partial", Type: FieldToggle},
		{Key: "filter", Type: FieldObject, Default: map[string]any{}, VisibleWhen: &Condition{AllOf: []Rule{{Field: "partial", Op: OpEq, Value: true}}}},
	}}}}
	cases := []struct {
		name string
		in   map[string]any
		want map[string]any
	}{
		{"absent", nil, map[string]any{"dry_run": false, "mode": "hard", "partial": false}},
		{"null is absent", map[string]any{"dry_run": nil, "mode": nil}, map[string]any{"dry_run": false, "mode": "hard", "partial": false}},
		{"empty takes the default", map[string]any{"mode": ""}, map[string]any{"dry_run": false, "mode": "hard", "partial": false}},
		{"given values win", map[string]any{"dry_run": true, "mode": "soft"}, map[string]any{"dry_run": true, "mode": "soft", "partial": false}},
		{"a shown field gets its default", map[string]any{"partial": true}, map[string]any{"dry_run": false, "mode": "hard", "partial": true, "filter": map[string]any{}}},
		{"undeclared keys pass through", map[string]any{"extra": 1, "gone": nil}, map[string]any{"dry_run": false, "mode": "hard", "partial": false, "extra": 1}},
	}
	for _, tc := range cases {
		if got := schema.RequestValues(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
