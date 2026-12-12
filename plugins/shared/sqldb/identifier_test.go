package sqldb

import (
	"regexp"
	"strings"
	"testing"
)

// The shared browser/server vectors carry this pattern literally; keep them in
// step when the rule changes.
func TestMySQLIdentifierPatternMatchesSharedVectors(t *testing.T) {
	want := `^[^ \t\n\r\f\v](?:.{0,62}[^ \t\n\r\f\v])?$`
	if got := MySQLIdentifiers.Validator().Value; got != want {
		t.Fatalf("pattern = %q, update sdk/plugin/testdata/conditions.json to match", got)
	}
}

func TestIdentifierValidatorAgreesWithNew(t *testing.T) {
	cases := []struct {
		name  string
		rule  Identifiers
		limit string
		ok    []string
		bad   []string
	}{
		{
			name:  "postgres",
			rule:  PostgresIdentifiers,
			limit: "63 bytes",
			ok:    []string{"a", "users", "Mixed Case Table", `quo"te`, "é表", strings.Repeat("a", 63)},
			bad:   []string{"", " a", "a ", " ", "\ta", strings.Repeat("a", 64)},
		},
		{
			name:  "mysql",
			rule:  MySQLIdentifiers,
			limit: "64 characters",
			ok:    []string{"a", "users", "Mixed Case Table", "quo`te", "é表", strings.Repeat("é", 64)},
			bad:   []string{"", " a", "a ", " ", "a\n", strings.Repeat("a", 65)},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.rule.Validator()
			re := regexp.MustCompile(v.Value.(string))
			if !strings.Contains(v.Message, tc.limit) {
				t.Errorf("message %q does not state the %s limit", v.Message, tc.limit)
			}
			for _, ok := range tc.ok {
				if !re.MatchString(ok) {
					t.Errorf("form pattern rejected %q", ok)
				}
				if _, err := tc.rule.New(ok); err != nil {
					t.Errorf("handler rejected %q accepted by the form: %v", ok, err)
				}
			}
			for _, bad := range tc.bad {
				if re.MatchString(bad) {
					t.Errorf("form pattern accepted %q", bad)
				}
			}
		})
	}
}

func TestExistingExplainsTheLengthLimit(t *testing.T) {
	_, err := PostgresIdentifiers.Existing(strings.Repeat("é", 32))
	if err == nil || !strings.Contains(err.Error(), "limited to 63 bytes") {
		t.Fatalf("err = %v, want the 63-byte limit", err)
	}
	_, err = MySQLIdentifiers.Existing(strings.Repeat("a", 65))
	if err == nil || !strings.Contains(err.Error(), "limited to 64 characters") {
		t.Fatalf("err = %v, want the 64-character limit", err)
	}
}
