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

// A panic on a goroutine no handler recovers ends the whole gateway (or the
// agent), so plugin, SDK, AI and agent code, which runs third-party clients,
// starts goroutines through plugin.Go or plugin.GoErr and hands callbacks run
// on their own goroutine through plugin.Guard.
func TestPluginGoroutinesRecover(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"plugins", "sdk", filepath.Join("internal", "ai"), filepath.Join("cmd", "agent")} {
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
				switch n := n.(type) {
				case *ast.GoStmt:
					t.Errorf("%s:%d starts a goroutine with a bare go statement; use plugin.Go or plugin.GoErr so a panic is recovered", rel, fset.Position(n.Pos()).Line)
				case *ast.CallExpr:
					if starter := unguardedCallback(n); starter != "" {
						t.Errorf("%s:%d passes %s a callback it runs on its own goroutine; wrap it in plugin.Guard so a panic is recovered", rel, fset.Position(n.Pos()).Line, starter)
					}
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

// unguardedCallback names the goroutine starter a call is (time.AfterFunc,
// context.AfterFunc or any X.Go other than plugin.Go) when its callback is not
// wrapped in plugin.Guard; otherwise it returns "".
func unguardedCallback(call *ast.CallExpr) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) == 0 {
		return ""
	}
	recv, _ := sel.X.(*ast.Ident)
	var starter string
	switch {
	case sel.Sel.Name == "AfterFunc" && recv != nil && (recv.Name == "time" || recv.Name == "context"):
		starter = recv.Name + ".AfterFunc"
	case sel.Sel.Name == "Go" && (recv == nil || recv.Name != "plugin"):
		starter = "a .Go method"
	default:
		return ""
	}
	if isGuard(call.Args[len(call.Args)-1]) {
		return ""
	}
	return starter
}

func isGuard(arg ast.Expr) bool {
	call, ok := arg.(*ast.CallExpr)
	if !ok {
		return false
	}
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		pkg, ok := fn.X.(*ast.Ident)
		return ok && pkg.Name == "plugin" && fn.Sel.Name == "Guard"
	case *ast.Ident:
		return fn.Name == "Guard"
	}
	return false
}
