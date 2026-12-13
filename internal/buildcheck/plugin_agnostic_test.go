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

// allowedMention is an identifier a manifest declares, or one ShellCN owns,
// that happens to equal a plugin name.
type allowedMention struct {
	file, name, reason string
}

var allowedMentions = []allowedMention{
	{"web/src/codemirror.ts", "postgresql", "SQL dialect a query editor declares as its language"},
	{"web/src/codemirror.ts", "mysql", "SQL dialect a query editor declares as its language"},
	{"web/src/codemirror.ts", "docker", "alias of the dockerfile editor language"},
	{"web/src/panels/query/formatQuery.ts", "postgresql", "SQL dialect name passed to the formatter"},
	{"web/src/panels/query/formatQuery.ts", "mysql", "SQL dialect name passed to the formatter"},
	{"web/src/panels/document/documentText.ts", "postgresql", "SQL language a document editor declares"},
	{"web/src/panels/document/documentText.ts", "mysql", "SQL language a document editor declares"},
	{"internal/store/db.go", "mysql", "ShellCN's own store driver, not the plugin"},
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
			for _, m := range pluginMentions(path, src, reg.names) {
				if a, ok := allowed(rel, m.name); ok {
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
			t.Errorf("allowlist entry %s %q is no longer needed; remove it", a.file, a.name)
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

func allowed(file, name string) (allowedMention, bool) {
	for _, a := range allowedMentions {
		if a.file == file && a.name == name {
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
			if text == name || strings.HasPrefix(text, name+".") {
				out = append(out, mention{name: name, text: tok.text, line: tok.line})
				break
			}
		}
	}
	return out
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
// identifiers and string literals, skipping // and /* */ comments and, in a
// Vue file, <!-- --> comments.
func scriptTokens(src []byte, vue bool) []codeToken {
	s := string(src)
	line := 1
	var out []codeToken
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\n':
			line++
			i++
		case strings.HasPrefix(s[i:], "//") && (i == 0 || s[i-1] != ':'):
			end := strings.IndexByte(s[i:], '\n')
			if end < 0 {
				return out
			}
			i += end
		case strings.HasPrefix(s[i:], "/*"):
			i = skipTo(s, i+2, "*/", &line)
		case vue && strings.HasPrefix(s[i:], "<!--"):
			i = skipTo(s, i+4, "-->", &line)
		case c == '"' || c == '\'' || c == '`':
			start, startLine := i+1, line
			i++
			for i < len(s) && s[i] != c {
				switch s[i] {
				case '\\':
					i++
				case '\n':
					line++
				}
				i++
			}
			out = append(out, codeToken{text: s[start:min(i, len(s))], line: startLine})
			i++
		case isWordByte(c):
			start := i
			for i < len(s) && isWordByte(s[i]) {
				i++
			}
			out = append(out, codeToken{text: s[start:i], line: line})
		default:
			i++
		}
	}
	return out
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
