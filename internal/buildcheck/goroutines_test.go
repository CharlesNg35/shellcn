package buildcheck_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// goStatementHomes are the only plugin or SDK sources allowed a bare go
// statement: the recovering helper itself and the test harness.
var goStatementHomes = []string{"sdk/plugin/safe.go", "sdk/plugintest/"}

// A panic on a goroutine no handler recovers ends the whole gateway, so
// plugin, SDK and AI code, which runs third-party clients, starts goroutines
// through plugin.Go or plugin.GoErr.
func TestPluginGoroutinesRecover(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"plugins", "sdk", filepath.Join("internal", "ai")} {
		walkErr := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
			if d.IsDir() {
				if d.Name() == "testdata" || d.Name() == "node_modules" {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || exempt(rel) {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if g, ok := n.(*ast.GoStmt); ok {
					t.Errorf("%s:%d starts a goroutine with a bare go statement; use plugin.Go or plugin.GoErr so a panic is recovered", rel, fset.Position(g.Pos()).Line)
				}
				return true
			})
			return nil
		})
		if walkErr != nil {
			t.Fatal(walkErr)
		}
	}
}

func exempt(rel string) bool {
	for _, home := range goStatementHomes {
		if rel == home || strings.HasPrefix(rel, home) {
			return true
		}
	}
	return false
}
