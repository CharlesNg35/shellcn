package filesystem

import (
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func homeFS() *memFS {
	m := newMemFS()
	m.home = "/home/u"
	m.dirs["/home"] = true
	m.dirs["/home/u"] = true
	m.dirs["/home/u/docs"] = true
	m.files["/home/u/docs/a.txt"] = []byte("a")
	m.files["/etc.conf"] = []byte("e")
	return m
}

func TestDeleteRefusesRootHomeAndShorthandPaths(t *testing.T) {
	for _, raw := range []string{"", " ", ".", "~", "~/", "/", "//", "/.", "/home", "/home/u", "/home/u/", "/home/u/docs/.."} {
		for _, recursive := range []string{"", "1"} {
			m := homeFS()
			_, err := op(t, m, "delete", map[string]string{"path": raw, "recursive": recursive}, nil)
			if !errors.Is(err, plugin.ErrInvalidInput) {
				t.Fatalf("delete %q recursive=%q: err = %v, want a refusal", raw, recursive, err)
			}
			if len(m.files) != 2 || !m.dirs["/home/u/docs"] {
				t.Fatalf("delete %q recursive=%q changed the tree: %v", raw, recursive, fileNames(m.files))
			}
		}
	}
}

func TestDeleteStillRemovesFoldersInsideHome(t *testing.T) {
	m := homeFS()
	if _, err := op(t, m, "delete", map[string]string{"path": "~/docs", "recursive": "true"}, nil); err != nil {
		t.Fatal(err)
	}
	if m.dirs["/home/u/docs"] || !m.dirs["/home/u"] {
		t.Fatalf("recursive delete of ~/docs left %v", m.dirs)
	}
}

func TestFlagParsesTheSameValuesEverywhere(t *testing.T) {
	for v, want := range map[string]bool{"1": true, "true": true, "TRUE": true, " 1 ": true, "0": false, "": false, "false": false, "yes": false} {
		if got := Flag(v); got != want {
			t.Fatalf("Flag(%q) = %v, want %v", v, got, want)
		}
	}
}
