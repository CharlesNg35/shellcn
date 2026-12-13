package mongodb

import (
	"errors"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestDeepNestingIsRefusedNotACrash(t *testing.T) {
	deep := strings.Repeat("[", 2_000_000)
	for name, input := range map[string]string{
		"shell":         "db.x.find({a: " + deep + "})",
		"constructors":  "db.x.find({a: " + strings.Repeat("NumberLong(", 200_000) + "1})",
		"extended json": `{"find": "x", "filter": {"a": ` + deep + `}}`,
		"past the cap":  "db.x.find({a: " + strings.Repeat("[", maxNesting) + "})",
	} {
		_, err := translateShell(input)
		if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), "nest deeper") {
			t.Errorf("%s: err = %v, want an invalid-input nesting error", name, err)
		}
	}
	ok := "db.x.find({a: " + strings.Repeat("[", 90) + strings.Repeat("]", 90) + "})"
	if _, err := translateShell(ok); err != nil {
		t.Errorf("90 levels of nesting were refused: %v", err)
	}
	if _, err := parseExtJSON(`{"a": ` + deep + `}`); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Errorf("parseExtJSON: err = %v, want invalid input", err)
	}
}

func TestServerSideJavaScriptIsFound(t *testing.T) {
	for statement, want := range map[string]bool{
		`db.c.find({ $where: "this.a > 1" })`:                                                         true,
		`db.c.find({ a: { $expr: { $function: { body: "f", args: [], lang: "js" } } } })`:             true,
		`db.c.aggregate([{ $group: { _id: null, x: { $accumulator: { init: "f", lang: "js" } } } }])`: true,
		`{"find": "c", "filter": {"$or": [{"$where": "1"}]}}`:                                         true,
		`db.c.find({ where: "$where" })`:                                                              false,
		`db.c.aggregate([{ $match: { a: 1 } }])`:                                                      false,
	} {
		cmd, err := translateShell(statement)
		if err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
		if got := runsServerJS(cmd.command); got != want {
			t.Errorf("%s: runsServerJS = %v, want %v", statement, got, want)
		}
	}
}

func TestCheckNestingIgnoresBracketsInStrings(t *testing.T) {
	if err := checkNesting(`{"a": "` + strings.Repeat("[", 500) + `\"[["}`); err != nil {
		t.Fatalf("brackets inside a string counted as nesting: %v", err)
	}
}
