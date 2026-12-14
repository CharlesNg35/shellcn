package filesystem

import (
	"errors"
	"strings"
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

// hidingFS is a server that shows a link to a folder as the folder itself, as
// Samba does by default.
type hidingFS struct{ *memFS }

func (h hidingFS) Filesystem() (Client, error) { return h, nil }
func (hidingFS) MayHideLinks() bool            { return true }

func TestRecursiveDeleteOnlyRemovesEmptyFoldersWhereLinksMayBeHidden(t *testing.T) {
	h := hidingFS{newMemFS()}
	h.dirs["/maybe-link"] = true
	h.files["/maybe-link/keep.txt"] = []byte("k")
	h.dirs["/empty"] = true
	h.files["/f.txt"] = []byte("f")

	_, err := op(t, h, "delete", map[string]string{"path": "/maybe-link", "recursive": "1"}, nil)
	if !errors.Is(err, plugin.ErrConflict) || !strings.Contains(err.Error(), "Empty it first") {
		t.Fatalf("err = %v, want a refusal that explains why", err)
	}
	if h.files["/maybe-link/keep.txt"] == nil {
		t.Fatal("a folder that may be a link was emptied")
	}
	for _, p := range []string{"/empty", "/f.txt"} {
		if _, err := op(t, h, "delete", map[string]string{"path": p, "recursive": "1"}, nil); err != nil {
			t.Fatalf("delete %s: %v", p, err)
		}
	}
	if h.dirs["/empty"] || h.files["/f.txt"] != nil {
		t.Fatal("empty folders and files must still delete")
	}
}
