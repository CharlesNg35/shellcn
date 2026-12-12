package filesystem

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func op(t *testing.T, sess plugin.Session, id string, params map[string]string, body any) (any, error) {
	t.Helper()
	var raw []byte
	if body != nil {
		raw = mustJSON(t, body)
	}
	return callRoute(fileRoutes()["test.files."+id], sess, params, raw)
}

func TestCopyRefusesToCopyAFolderIntoItself(t *testing.T) {
	m := newMemFS()
	m.dirs["/a"] = true
	m.dirs["/a/sub"] = true
	m.files["/a/f.txt"] = []byte("f")

	for _, dest := range []string{"/a", "/a/sub"} {
		_, err := op(t, m, "copy", nil, map[string]any{"paths": []string{"/a"}, "destination": dest})
		if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), "into itself") {
			t.Fatalf("copy /a into %s: err = %v, want an into-itself error", dest, err)
		}
	}
	if len(m.files) != 1 {
		t.Fatalf("a refused copy must not write anything: %v", fileNames(m.files))
	}
}

func TestMoveRefusesToMoveAFolderIntoItself(t *testing.T) {
	m := newMemFS()
	m.dirs["/a"] = true
	m.dirs["/a/sub"] = true
	_, err := op(t, m, "move", nil, map[string]any{"paths": []string{"/a"}, "destination": "/a/sub"})
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("move into itself: err = %v", err)
	}
	if !m.dirs["/a"] {
		t.Fatal("refused move changed the tree")
	}
}

func TestCopyDuplicatesATreeOnAnyBackend(t *testing.T) {
	m := newMemFS()
	m.dirs["/src"] = true
	m.dirs["/src/d"] = true
	m.dirs["/dest"] = true
	m.files["/src/x.txt"] = []byte("x")
	m.files["/src/d/y.txt"] = []byte("y")

	if _, err := op(t, m, "copy", nil, map[string]any{"paths": []string{"/src"}, "destination": "/dest"}); err != nil {
		t.Fatal(err)
	}
	if string(m.files["/dest/src/x.txt"]) != "x" || string(m.files["/dest/src/d/y.txt"]) != "y" {
		t.Fatalf("tree not copied: %v", fileNames(m.files))
	}
}

func TestCopyAndMoveAskBeforeReplacing(t *testing.T) {
	m := newMemFS()
	m.dirs["/dest"] = true
	m.files["/a.txt"] = []byte("new")
	m.files["/dest/a.txt"] = []byte("old")

	for _, id := range []string{"copy", "move"} {
		_, err := op(t, m, id, nil, map[string]any{"paths": []string{"/a.txt"}, "destination": "/dest"})
		if !errors.Is(err, plugin.ErrConflict) || !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("%s onto an existing file: err = %v, want ErrConflict", id, err)
		}
		if string(m.files["/dest/a.txt"]) != "old" {
			t.Fatalf("%s replaced a file without consent", id)
		}
	}
	if _, err := op(t, m, "copy", nil, map[string]any{"paths": []string{"/a.txt"}, "destination": "/dest", "overwrite": true}); err != nil {
		t.Fatal(err)
	}
	if string(m.files["/dest/a.txt"]) != "new" {
		t.Fatal("overwrite copy did not replace the file")
	}
}

func TestCopyRecreatesSymlinksInsteadOfFollowingLoops(t *testing.T) {
	l := newLinkFS()
	l.dirs["/a"] = true
	l.files["/a/f.txt"] = []byte("f")
	l.links["/a/loop"] = "/a"
	l.dirs["/b"] = true

	if _, err := op(t, l, "copy", nil, map[string]any{"paths": []string{"/a"}, "destination": "/b"}); err != nil {
		t.Fatalf("copy with a link loop: %v", err)
	}
	if string(l.files["/b/a/f.txt"]) != "f" {
		t.Fatalf("files not copied: %v", fileNames(l.files))
	}
	if l.links["/b/a/loop"] != "/a" {
		t.Fatalf("link should be recreated, links = %v", l.links)
	}
}

func TestCopyStopsAtTheDepthLimit(t *testing.T) {
	prev := copyMaxDepth
	copyMaxDepth = 3
	t.Cleanup(func() { copyMaxDepth = prev })
	m := newMemFS()
	p := "/deep"
	for range 5 {
		m.dirs[p] = true
		p += "/d"
	}
	m.dirs["/out"] = true
	_, err := op(t, m, "copy", nil, map[string]any{"paths": []string{"/deep"}, "destination": "/out"})
	if !errors.Is(err, plugin.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestUploadAsksBeforeReplacingAFile(t *testing.T) {
	m := newMemFS()
	m.files["/a.txt"] = []byte("old")
	upload := func(params map[string]string) error {
		rc := plugin.NewMultipartRequestContext(context.Background(), plugin.User{}, m, params, nil, nil,
			map[string][]plugin.UploadedFile{"files": {makeUpload(t, "a.txt", []byte("new"))}})
		_, err := fileRoutes()["test.files.upload"].Handle(rc)
		return err
	}
	err := upload(map[string]string{"path": "/"})
	if !errors.Is(err, plugin.ErrConflict) || !strings.Contains(err.Error(), "a.txt") {
		t.Fatalf("err = %v, want a conflict naming the file", err)
	}
	if string(m.files["/a.txt"]) != "old" {
		t.Fatal("upload replaced a file without consent")
	}
	if err := upload(map[string]string{"path": "/", "overwrite": "1"}); err != nil {
		t.Fatal(err)
	}
	if string(m.files["/a.txt"]) != "new" {
		t.Fatal("confirmed overwrite did not replace the file")
	}
}

func TestRenameAndMkdirNeverClobber(t *testing.T) {
	m := newMemFS()
	m.files["/a.txt"] = []byte("a")
	m.files["/b.txt"] = []byte("b")
	m.dirs["/d"] = true

	if _, err := op(t, m, "rename", map[string]string{"path": "/a.txt"}, map[string]any{"name": "b.txt"}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("rename onto an existing file: %v", err)
	}
	if string(m.files["/b.txt"]) != "b" || string(m.files["/a.txt"]) != "a" {
		t.Fatal("rename clobbered a file")
	}
	if _, err := op(t, m, "mkdir", map[string]string{"path": "/"}, map[string]any{"name": "a.txt"}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("mkdir over an existing file: %v", err)
	}
}

func TestDeleteRequiresExplicitRecursionForNonEmptyFolders(t *testing.T) {
	m := newMemFS()
	m.dirs["/d"] = true
	m.dirs["/d/sub"] = true
	m.files["/d/sub/f.txt"] = []byte("f")
	m.dirs["/empty"] = true

	_, err := op(t, m, "delete", map[string]string{"path": "/d"}, nil)
	if !errors.Is(err, plugin.ErrConflict) || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("err = %v, want a not-empty conflict", err)
	}
	if !m.dirs["/d/sub"] || m.files["/d/sub/f.txt"] == nil {
		t.Fatal("non-recursive delete removed content")
	}
	if _, err := op(t, m, "delete", map[string]string{"path": "/empty"}, nil); err != nil {
		t.Fatalf("an empty folder deletes without recursion: %v", err)
	}
	if _, err := op(t, m, "delete", map[string]string{"path": "/d", "recursive": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	if m.dirs["/d"] || m.dirs["/d/sub"] || len(m.files) != 0 {
		t.Fatalf("recursive delete left %v %v", fileNames(m.files), m.dirs)
	}
}

func TestRecursiveDeleteRemovesLinksNotTheirTargets(t *testing.T) {
	l := newLinkFS()
	l.dirs["/keep"] = true
	l.files["/keep/precious.txt"] = []byte("p")
	l.dirs["/d"] = true
	l.links["/d/link"] = "/keep"

	if _, err := op(t, l, "delete", map[string]string{"path": "/d", "recursive": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(l.files["/keep/precious.txt"], []byte("p")) {
		t.Fatal("recursive delete followed a symlink into its target")
	}
	if _, ok := l.links["/d/link"]; ok || l.dirs["/d"] {
		t.Fatal("recursive delete left the folder or link behind")
	}
}

func TestListingMarksSymlinkedFoldersNavigable(t *testing.T) {
	l := newLinkFS()
	l.dirs["/real"] = true
	l.files["/file.txt"] = []byte("x")
	l.links["/to-dir"] = "/real"
	l.links["/to-file"] = "/file.txt"

	out, err := op(t, l, "list", map[string]string{"path": "/"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]FileEntry{}
	for _, e := range out.(FilePage).Items {
		byName[e.Name] = e
	}
	if !byName["to-dir"].IsDir || byName["to-dir"].Symlink != "/real" {
		t.Fatalf("link to a folder should be navigable: %+v", byName["to-dir"])
	}
	if byName["to-file"].IsDir || byName["to-file"].Symlink != "/file.txt" {
		t.Fatalf("link to a file stays a file: %+v", byName["to-file"])
	}
}

func fileNames(files map[string][]byte) []string {
	out := make([]string, 0, len(files))
	for k := range files {
		out = append(out, k)
	}
	return out
}
