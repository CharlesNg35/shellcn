package buildcheck_test

import (
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/plugins"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// allowedMention is one source line, matched exactly after trimming, whose
// plugin name is an identifier a manifest declares or one ShellCN owns. It is
// keyed by line so a real special case added to the same file still fails.
type allowedMention struct {
	file, line, reason string
}

var allowedMentions = []allowedMention{
	{"internal/store/db.go", `DriverMySQL    Driver = "mysql"`, "ShellCN's own store driver, not the plugin"},
	{"internal/store/mysql.go", "*mysql.Dialector", "the GORM MySQL dialector of ShellCN's own store, not the plugin"},
	{"internal/store/mysql.go", "return keyedMySQL{mysql.Open(strict).(*mysql.Dialector)}, nil", "the GORM MySQL dialector of ShellCN's own store, not the plugin"},
	{"internal/store/mysql.go", "m := d.Dialector.Migrator(db).(mysql.Migrator)", "the GORM MySQL migrator of ShellCN's own store, not the plugin"},
	{"web/src/codemirror.ts", "MySQL,", "CodeMirror's SQL dialect import"},
	{"web/src/codemirror.ts", "PostgreSQL,", "CodeMirror's SQL dialect import"},
	{"web/src/codemirror.ts", "postgres: PostgreSQL,", "SQL dialect a query editor declares as its language"},
	{"web/src/codemirror.ts", "postgresql: PostgreSQL,", "SQL dialect a query editor declares as its language"},
	{"web/src/codemirror.ts", "mysql: MySQL,", "SQL dialect a query editor declares as its language"},
	{"web/src/codemirror.ts", `case "postgresql":`, "SQL dialect a query editor declares as its language"},
	{"web/src/codemirror.ts", `case "mysql":`, "SQL dialect a query editor declares as its language"},
	{"web/src/codemirror.ts", `case "docker":`, "alias of the dockerfile editor language"},
	{"web/src/codemirror.ts", `"postgresql",`, "SQL dialect a query editor declares as its language"},
	{"web/src/codemirror.ts", `"mysql",`, "SQL dialect a query editor declares as its language"},
	{"web/src/panels/document/documentText.ts", `"postgresql",`, "SQL language a document editor declares"},
	{"web/src/panels/document/documentText.ts", `"mysql",`, "SQL language a document editor declares"},
	{"web/src/panels/query/formatQuery.ts", `postgres: "postgresql",`, "SQL dialect name passed to the formatter"},
	{"web/src/panels/query/formatQuery.ts", `postgresql: "postgresql",`, "SQL dialect name passed to the formatter"},
	{"web/src/panels/query/formatQuery.ts", `mysql: "mysql",`, "SQL dialect name passed to the formatter"},
}

type registrar struct{ names []string }

func (r *registrar) MustRegister(p plugin.Plugin) {
	r.names = append(r.names, strings.ToLower(p.Manifest().Name))
}

// The core and the frontend render whatever a manifest declares; a plugin
// name in them is a feature that belongs in the plugin.
func TestCoreAndFrontendArePluginAgnostic(t *testing.T) {
	reg := &registrar{}
	plugins.Register(reg)
	if len(reg.names) == 0 {
		t.Fatal("no plugins registered")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	used := map[allowedMention]bool{}
	for _, dir := range []string{"internal", "sdk", "web/src"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "node_modules" || d.Name() == "gen" {
					return filepath.SkipDir
				}
				return nil
			}
			if !scannedFile(path) {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			lines := strings.Split(string(src), "\n")
			for _, m := range pluginMentions(path, src, reg.names) {
				if a, ok := allowed(rel, strings.TrimSpace(lines[m.line-1])); ok {
					used[a] = true
					continue
				}
				t.Errorf("%s:%d mentions the %q plugin (%s). The core (internal/, sdk/) and the frontend (web/src/) must stay plugin-agnostic: move this feature into plugins/%s/ and expose it through a generic manifest or SDK capability that any plugin can declare. Only an identifier a manifest declares (a language name) or ShellCN's own may be allowlisted in %s, with its reason.",
					rel, m.line, m.name, m.text, m.name, "internal/buildcheck/plugin_agnostic_test.go")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range allowedMentions {
		if !used[a] {
			t.Errorf("allowlist entry %s %q matches no line any more; remove or update it", a.file, a.line)
		}
	}
}

func scannedFile(path string) bool {
	if strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, ".d.ts") {
		return false
	}
	base := filepath.Base(path)
	for _, marker := range []string{".test.", ".spec."} {
		if strings.Contains(base, marker) {
			return false
		}
	}
	switch filepath.Ext(path) {
	case ".go", ".ts", ".vue":
		return true
	}
	return false
}

func allowed(file, line string) (allowedMention, bool) {
	for _, a := range allowedMentions {
		if a.file == file && a.line == line {
			return a, true
		}
	}
	return allowedMention{}, false
}

type mention struct {
	name, text string
	line       int
}

// pluginMentions lists the string literals and identifiers in src (comments
// excluded) that are a plugin name, or a literal scoped by one such as
// "docker.networks.list".
func pluginMentions(path string, src []byte, names []string) []mention {
	var out []mention
	for _, tok := range codeTokens(path, src) {
		text := strings.ToLower(tok.text)
		for _, name := range names {
			if text == name || scopedBy(text, name) {
				out = append(out, mention{name: name, text: tok.text, line: tok.line})
				break
			}
		}
	}
	return out
}

// scopedBy reports whether text is an identifier scoped by name, such as a
// route ("docker.networks.list"), a key ("docker:x"), a path ("docker/ps") or
// a compound ("docker-compose"). An underscore is not a scope: the SDK's
// generic credential kinds are named ssh_private_key and ssh_password.
func scopedBy(text, name string) bool {
	if !strings.HasPrefix(text, name) || len(text) == len(name) {
		return false
	}
	return strings.IndexByte(".:/-", text[len(name)]) >= 0
}

type codeToken struct {
	text string
	line int
}

func codeTokens(path string, src []byte) []codeToken {
	if strings.HasSuffix(path, ".go") {
		return goTokens(src)
	}
	return scriptTokens(src, strings.HasSuffix(path, ".vue"))
}

func goTokens(src []byte) []codeToken {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0)
	var out []codeToken
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		switch tok {
		case token.IDENT:
			out = append(out, codeToken{text: lit, line: file.Line(pos)})
		case token.STRING:
			if text, err := strconv.Unquote(lit); err == nil {
				out = append(out, codeToken{text: text, line: file.Line(pos)})
			}
		}
	}
}

// scriptTokens splits TypeScript (and a Vue SFC's script and template) into
// identifiers and string literals, skipping // and /* */ comments, regex
// literals and, in a Vue file, <!-- --> comments. The expressions inside a
// template literal's ${} are lexed as code.
func scriptTokens(src []byte, vue bool) []codeToken {
	l := &scriptLexer{s: string(src), line: 1, vue: vue}
	l.code(false)
	return l.out
}

type scriptLexer struct {
	s    string
	i    int
	line int
	vue  bool
	out  []codeToken
	// prev is the last significant byte, which tells a regex literal from a
	// division.
	prev byte
}

// code lexes until the end of input or, inside a template expression, the
// closing brace that matches its ${.
func (l *scriptLexer) code(inTemplate bool) {
	depth := 0
	for l.i < len(l.s) {
		c := l.s[l.i]
		rest := l.s[l.i:]
		switch {
		case c == '\n':
			l.line++
			l.i++
		case c == ' ' || c == '\t' || c == '\r':
			l.i++
		case strings.HasPrefix(rest, "//") && (l.i == 0 || l.s[l.i-1] != ':'):
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				l.i = len(l.s)
				return
			}
			l.i += end
		case strings.HasPrefix(rest, "/*"):
			l.i = skipTo(l.s, l.i+2, "*/", &l.line)
		case l.vue && strings.HasPrefix(rest, "<!--"):
			l.i = skipTo(l.s, l.i+4, "-->", &l.line)
		case c == '/' && l.regexAllowed():
			l.regex()
		case c == '"' || c == '\'':
			l.quoted(c)
		case c == '`':
			l.template()
		case isWordByte(c):
			start := l.i
			for l.i < len(l.s) && isWordByte(l.s[l.i]) {
				l.i++
			}
			l.out = append(l.out, codeToken{text: l.s[start:l.i], line: l.line})
			l.prev = 'a'
		default:
			if inTemplate {
				switch c {
				case '{':
					depth++
				case '}':
					if depth == 0 {
						l.i++
						return
					}
					depth--
				}
			}
			l.prev = c
			l.i++
		}
	}
}

// regexAllowed reports whether a slash here starts a regex literal: after an
// operator or an opening bracket, never after a value.
func (l *scriptLexer) regexAllowed() bool {
	return l.prev == 0 || strings.IndexByte("(,=:[!&|?{};+-*%<>~^", l.prev) >= 0
}

func (l *scriptLexer) regex() {
	l.i++
	inClass := false
	for l.i < len(l.s) && l.s[l.i] != '\n' {
		c := l.s[l.i]
		switch {
		case c == '\\':
			l.i++
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '/' && !inClass:
			l.i++
			for l.i < len(l.s) && isWordByte(l.s[l.i]) {
				l.i++
			}
			l.prev = 'a'
			return
		}
		l.i++
	}
	l.prev = 'a'
}

func (l *scriptLexer) quoted(q byte) {
	start, startLine := l.i+1, l.line
	l.i++
	for l.i < len(l.s) && l.s[l.i] != q {
		switch l.s[l.i] {
		case '\\':
			l.i++
		case '\n':
			l.line++
		}
		l.i++
	}
	l.out = append(l.out, codeToken{text: l.s[start:min(l.i, len(l.s))], line: startLine})
	l.i++
	l.prev = 'a'
}

// template emits each literal piece of a template string as its own token
// and lexes every ${} expression as code.
func (l *scriptLexer) template() {
	l.i++
	start, startLine := l.i, l.line
	flush := func() {
		if l.i > start {
			l.out = append(l.out, codeToken{text: l.s[start:min(l.i, len(l.s))], line: startLine})
		}
	}
	for l.i < len(l.s) && l.s[l.i] != '`' {
		switch {
		case l.s[l.i] == '\\':
			l.i += 2
			continue
		case l.s[l.i] == '\n':
			l.line++
		case strings.HasPrefix(l.s[l.i:], "${"):
			flush()
			l.i += 2
			l.prev = '{'
			l.code(true)
			start, startLine = l.i, l.line
			continue
		}
		l.i++
	}
	flush()
	l.i++
	l.prev = 'a'
}

func skipTo(s string, from int, end string, line *int) int {
	n := strings.Index(s[from:], end)
	if n < 0 {
		return len(s)
	}
	*line += strings.Count(s[from:from+n], "\n")
	return from + n + len(end)
}

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func TestPluginMentionsSkipCommentsAndFindLiterals(t *testing.T) {
	names := []string{"docker", "ssh"}
	src := "// docker in a comment\n/* ssh */ const url = \"https://x\";\nif (p === 'docker') {}\nconst r = `ssh.exec`;\nconst sshKey = 1;\n"
	got := pluginMentions("x.ts", []byte(src), names)
	if len(got) != 2 || got[0].line != 3 || got[1].text != "ssh.exec" {
		t.Fatalf("mentions = %+v, want docker on line 3 and ssh.exec", got)
	}
	vue := "<template><!-- docker --><div /></template>"
	if got := pluginMentions("x.vue", []byte(vue), names); len(got) != 0 {
		t.Fatalf("a Vue comment was scanned: %+v", got)
	}
}

func TestPluginMentionsSeeTemplateExpressionsScopesAndRegexes(t *testing.T) {
	names := []string{"docker", "ssh"}
	cases := map[string]string{
		"template expression": "const a = `id-${p === 'docker' ? 1 : 2}`;",
		"nested template":     "const a = `x${`y${'docker'}`}`;",
		"colon scope":         "const k = 'docker:containers';",
		"slash scope":         "const k = 'docker/ps';",
		"dash scope":          "const k = 'docker-compose';",
		"regex with slashes":  "const r = /a\\/\\//; if (p === 'docker') {}",
		"regex class slash":   "const r = /[/]x/g; if (p === 'docker') {}",
	}
	for name, src := range cases {
		if got := pluginMentions("x.ts", []byte(src), names); len(got) != 1 || got[0].name != "docker" {
			t.Errorf("%s: mentions = %+v, want one docker", name, got)
		}
	}
	clean := map[string]string{
		"division":           "const a = b / 2; const c = d / 3; // docker",
		"underscore kind":    "const k = 'ssh_private_key';",
		"template text only": "const a = `see the ${n} items`;",
	}
	for name, src := range clean {
		if got := pluginMentions("x.ts", []byte(src), names); len(got) != 0 {
			t.Errorf("%s: mentions = %+v, want none", name, got)
		}
	}
}
