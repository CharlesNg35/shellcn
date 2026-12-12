package plugin

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type conditionVectors struct {
	Rules []struct {
		Name     string         `json:"name"`
		Rule     Rule           `json:"rule"`
		Values   map[string]any `json:"values"`
		Expected bool           `json:"expected"`
	} `json:"rules"`
	Conditions []struct {
		Name      string         `json:"name"`
		Condition Condition      `json:"condition"`
		Values    map[string]any `json:"values"`
		Expected  bool           `json:"expected"`
	} `json:"conditions"`
	Validation []struct {
		Name    string         `json:"name"`
		Fields  []Field        `json:"fields"`
		Values  map[string]any `json:"values"`
		Context map[string]any `json:"context"`
		Errors  []FieldError   `json:"errors"`
	} `json:"validation"`
}

func loadConditionVectors(t *testing.T) conditionVectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/conditions.json")
	if err != nil {
		t.Fatal(err)
	}
	var v conditionVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Rules) == 0 || len(v.Conditions) == 0 || len(v.Validation) == 0 {
		t.Fatal("condition vectors are empty")
	}
	return v
}

func TestConditionVectorsRules(t *testing.T) {
	for _, tc := range loadConditionVectors(t).Rules {
		t.Run(tc.Name, func(t *testing.T) {
			if got := matchRule(tc.Rule, resolveField(tc.Values, tc.Rule.Field)); got != tc.Expected {
				t.Fatalf("matchRule = %v, want %v", got, tc.Expected)
			}
		})
	}
}

func TestConditionVectorsConditions(t *testing.T) {
	for _, tc := range loadConditionVectors(t).Conditions {
		t.Run(tc.Name, func(t *testing.T) {
			if got := visible(&tc.Condition, tc.Values); got != tc.Expected {
				t.Fatalf("visible = %v, want %v", got, tc.Expected)
			}
		})
	}
}

func TestConditionVectorsValidation(t *testing.T) {
	for _, tc := range loadConditionVectors(t).Validation {
		t.Run(tc.Name, func(t *testing.T) {
			schema := Schema{Groups: []Group{{Name: "g", Fields: tc.Fields}}}
			got := FieldErrorsFrom(schema.ValidateValuesWithContext(tc.Values, nil, tc.Context))
			want := tc.Errors
			if len(want) == 0 {
				want = nil
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("errors = %#v, want %#v", got, want)
			}
		})
	}
}
