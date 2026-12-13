// Package buildcheck_test guards the build itself rather than any package.
package buildcheck_test

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A file named like foo_js_test.go or bar_windows.go is silently left out of
// the build on other platforms: its tests never run and nothing says so. A
// file may only be excluded on purpose, with an explicit //go:build line.
func TestNoGoFileIsExcludedByAccident(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not on PATH")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, module := range []string{root, filepath.Join(root, "sdk")} {
		cmd := exec.Command(goBin, "list", "-f", `{{$dir := .Dir}}{{range .IgnoredGoFiles}}{{$dir}}/{{.}}{{"\n"}}{{end}}`, "./...")
		cmd.Dir = module
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list in %s: %v", module, err)
		}
		for _, path := range strings.Fields(string(out)) {
			if !hasBuildLine(t, path) {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s is left out of the build by its _GOOS/_GOARCH name; rename it, or add a //go:build line if that is intended", rel)
			}
		}
	}
}

func hasBuildLine(t *testing.T, path string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "//go:build "):
			return true
		case strings.HasPrefix(line, "package "):
			return false
		}
	}
	return false
}
