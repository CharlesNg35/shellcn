package sqldb

import (
	"regexp"
	"strings"
	"testing"
)

func TestIdentifierPatternMatchesNewNames(t *testing.T) {
	re := regexp.MustCompile(IdentifierPattern)
	for _, ok := range []string{"a", "users", "Mixed Case Table", `quo"te`, "é表", strings.Repeat("a", 64)} {
		if !re.MatchString(ok) {
			t.Errorf("form pattern rejected %q", ok)
		}
		if _, err := MySQLIdentifiers.New(ok); err != nil {
			t.Errorf("handler rejected %q accepted by the form: %v", ok, err)
		}
	}
	for _, bad := range []string{"", " a", "a ", " ", strings.Repeat("a", 65)} {
		if re.MatchString(bad) {
			t.Errorf("form pattern accepted %q", bad)
		}
	}
}

func TestIdentifierValidatorExplainsItself(t *testing.T) {
	if IdentifierValidator.Value != IdentifierPattern || IdentifierValidator.Message == "" {
		t.Fatalf("validator = %+v", IdentifierValidator)
	}
}
