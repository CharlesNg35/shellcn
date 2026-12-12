package mysql

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A literal quoted for one sql_mode and parsed under another can end early, so
// the quoter may only be built where the mode was read: execWithLiterals.
func TestLiteralQuoterOnlyBuiltByExecWithLiterals(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		uses := strings.Count(string(src), "literalQuoter{")
		want := 0
		if file == "literal.go" {
			want = 1
		}
		if uses != want {
			t.Errorf("%s builds literalQuoter %d times, want %d (only execWithLiterals may)", file, uses, want)
		}
	}
}

func TestQuotedLiteralCannotEndEarlyInItsMode(t *testing.T) {
	hostile := `\' , 'x'@'%' IDENTIFIED BY 'p`
	if got := (literalQuoter{}).quote(hostile); got != `'\\'' , ''x''@''%'' IDENTIFIED BY ''p'` {
		t.Errorf("default mode = %s", got)
	}
	if got := (literalQuoter{noBackslashEscapes: true}).quote(hostile); got != `'\'' , ''x''@''%'' IDENTIFIED BY ''p'` {
		t.Errorf("NO_BACKSLASH_ESCAPES = %s", got)
	}
}
