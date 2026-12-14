package filesystem

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func uploadFile(t *testing.T, sess plugin.Session, dir, name, content string, overwrite bool) error {
	t.Helper()
	params := map[string]string{"path": dir}
	if overwrite {
		params["overwrite"] = "1"
	}
	rc := plugin.NewMultipartRequestContext(context.Background(), plugin.User{}, sess, params, nil, nil,
		map[string][]plugin.UploadedFile{"files": {makeUpload(t, name, []byte(content))}})
	_, err := fileRoutes()["test.files.upload"].Handle(rc)
	return err
}

func noTempFiles(t *testing.T, files map[string][]byte) {
	t.Helper()
	for p := range files {
		if strings.Contains(p, ".shellcn-") {
			t.Fatalf("temporary file left behind: %s", p)
		}
	}
}

func linkedDest() *linkFS {
	l := newLinkFS()
	l.dirs["/outside"] = true
	l.files["/outside/secret"] = []byte("secret")
	l.dirs["/dest"] = true
	l.links["/dest/foo"] = "/outside/secret"
	l.dirs["/src"] = true
	l.files["/src/foo"] = []byte("new")
	return l
}

func TestOverwriteReplacesADestinationLinkInsteadOfWritingThroughIt(t *testing.T) {
	for name, run := range map[string]func(t *testing.T, l *linkFS) error{
		"copy": func(t *testing.T, l *linkFS) error {
			_, err := op(t, l, "copy", nil, map[string]any{"paths": []string{"/src/foo"}, "destination": "/dest", "overwrite": true})
			return err
		},
		"move": func(t *testing.T, l *linkFS) error {
			_, err := op(t, l, "move", nil, map[string]any{"paths": []string{"/src/foo"}, "destination": "/dest", "overwrite": true})
			return err
		},
		"upload": func(t *testing.T, l *linkFS) error {
			return uploadFile(t, l, "/dest", "foo", "new", true)
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := linkedDest()
			if err := run(t, l); err != nil {
				t.Fatal(err)
			}
			if string(l.files["/outside/secret"]) != "secret" {
				t.Fatal("the overwrite wrote through the link into its target")
			}
			if _, isLink := l.links["/dest/foo"]; isLink || string(l.files["/dest/foo"]) != "new" {
				t.Fatalf("the link was not replaced by the new file: links=%v files=%v", l.links, fileNames(l.files))
			}
			noTempFiles(t, l.files)
		})
	}
}

func TestAFailedOverwriteKeepsTheOriginalFile(t *testing.T) {
	for name, run := range map[string]func(t *testing.T, m *memFS) error{
		"copy": func(t *testing.T, m *memFS) error {
			_, err := op(t, m, "copy", nil, map[string]any{"paths": []string{"/src/a.txt"}, "destination": "/", "overwrite": true})
			return err
		},
		"upload": func(t *testing.T, m *memFS) error {
			return uploadFile(t, m, "/", "a.txt", "brand new content", true)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMemFS()
			m.files["/a.txt"] = []byte("old")
			m.dirs["/src"] = true
			m.files["/src/a.txt"] = []byte("brand new content")
			m.failWrite = func(p string) bool { return !strings.HasPrefix(p, "/src/") }
			if err := run(t, m); err == nil {
				t.Fatal("the failed write must be reported")
			}
			if string(m.files["/a.txt"]) != "old" {
				t.Fatalf("original = %q, want it untouched", m.files["/a.txt"])
			}
			noTempFiles(t, m.files)
		})
	}
}

func TestAMoveOverwriteKeepsTheTargetWhenTheRenameFails(t *testing.T) {
	m := newMemFS()
	m.dirs["/src"] = true
	m.files["/src/a.txt"] = []byte("new")
	m.files["/a.txt"] = []byte("old")
	m.renameErr = map[string]error{"/src/a.txt": os.ErrPermission}
	_, err := op(t, m, "move", nil, map[string]any{"paths": []string{"/src/a.txt"}, "destination": "/", "overwrite": true})
	if err == nil {
		t.Fatal("the failed rename must be reported")
	}
	if string(m.files["/a.txt"]) != "old" || string(m.files["/src/a.txt"]) != "new" {
		t.Fatalf("a failed move lost data: %v", fileNames(m.files))
	}
	noTempFiles(t, m.files)
}

func TestAFailedCopyReportsHowFarItGot(t *testing.T) {
	m := newMemFS()
	m.dirs["/src"] = true
	m.dirs["/src/tree"] = true
	m.files["/src/one.txt"] = []byte("1")
	m.files["/src/tree/a.txt"] = []byte("a")
	m.files["/src/tree/b.txt"] = []byte("b")
	m.files["/src/three.txt"] = []byte("3")
	m.dirs["/dest"] = true
	m.openErr = map[string]error{"/src/tree/b.txt": os.ErrPermission}

	_, err := op(t, m, "copy", nil, map[string]any{"paths": []string{"/src/one.txt", "/src/tree", "/src/three.txt"}, "destination": "/dest"})
	if !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("err = %v, want the cause kept", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "partially copied 1 of 3") || !strings.Contains(msg, "tree is incomplete") {
		t.Fatalf("message %q must say how far the copy got", msg)
	}
}

func TestAFailedMoveReportsHowFarItGot(t *testing.T) {
	m := newMemFS()
	m.dirs["/dest"] = true
	m.files["/a.txt"] = []byte("a")
	m.files["/b.txt"] = []byte("b")
	m.renameErr = map[string]error{"/b.txt": os.ErrPermission}
	_, err := op(t, m, "move", nil, map[string]any{"paths": []string{"/a.txt", "/b.txt"}, "destination": "/dest"})
	if err == nil || !strings.Contains(err.Error(), "partially moved 1 of 2") {
		t.Fatalf("err = %v, want the progress", err)
	}
}

// exclusiveFS records which writes asked the server to refuse an existing file.
type exclusiveFS struct {
	*memFS
	exclusive []string
}

func (e *exclusiveFS) Filesystem() (Client, error) { return e, nil }

func (e *exclusiveFS) WriteNew(ctx context.Context, p string, r io.Reader) error {
	if _, ok := e.files[p]; ok {
		return fmt.Errorf("create %s: %w", p, os.ErrExist)
	}
	e.exclusive = append(e.exclusive, p)
	return e.Write(ctx, p, r)
}

func TestNewFilesAreCreatedExclusively(t *testing.T) {
	e := &exclusiveFS{memFS: newMemFS()}
	e.dirs["/src"] = true
	e.files["/src/c.txt"] = []byte("c")
	if err := uploadFile(t, e, "/", "u.txt", "u", false); err != nil {
		t.Fatal(err)
	}
	if _, err := op(t, e, "copy", nil, map[string]any{"paths": []string{"/src/c.txt"}, "destination": "/"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(e.exclusive, ",") != "/u.txt,/c.txt" {
		t.Fatalf("exclusive creates = %v", e.exclusive)
	}
}

func TestAFileCreatedConcurrentlyIsAConflict(t *testing.T) {
	e := &exclusiveFS{memFS: newMemFS()}
	err := mapClientError(e, e.WriteNew(context.Background(), "/x", strings.NewReader("")))
	if err != nil {
		t.Fatal(err)
	}
	err = mapClientError(e, e.WriteNew(context.Background(), "/x", strings.NewReader("")))
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}
}

func TestRecursiveDeleteHasNoEntryCap(t *testing.T) {
	prev := copyMaxEntries
	copyMaxEntries = 3
	t.Cleanup(func() { copyMaxEntries = prev })
	m := newMemFS()
	m.dirs["/big"] = true
	for i := range 10 {
		m.files[fmt.Sprintf("/big/f%d", i)] = []byte("x")
	}
	if _, err := op(t, m, "delete", map[string]string{"path": "/big", "recursive": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	if m.dirs["/big"] || len(m.files) != 0 {
		t.Fatalf("left %v", fileNames(m.files))
	}
}

// foldFS is a case-insensitive share: any spelling of a name finds the entry.
type foldFS struct{ *memFS }

func (f foldFS) Filesystem() (Client, error) { return f, nil }

func (f foldFS) Stat(ctx context.Context, p string) (os.FileInfo, error) {
	for name := range f.files {
		if strings.EqualFold(name, p) {
			return f.memFS.Stat(ctx, name)
		}
	}
	return f.memFS.Stat(ctx, p)
}

func TestCaseOnlyRenameNeverReplacesADifferentFile(t *testing.T) {
	m := newMemFS()
	m.files["/a"] = []byte("lower")
	m.files["/A"] = []byte("upper")
	_, err := op(t, m, "rename", map[string]string{"path": "/a"}, map[string]any{"name": "A"})
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}
	if string(m.files["/A"]) != "upper" || string(m.files["/a"]) != "lower" {
		t.Fatal("a case-only rename replaced another file")
	}
}

func TestCaseOnlyRenameWorksOnCaseInsensitiveShares(t *testing.T) {
	f := foldFS{newMemFS()}
	f.files["/report.txt"] = []byte("r")
	if _, err := op(t, f, "rename", map[string]string{"path": "/report.txt"}, map[string]any{"name": "Report.txt"}); err != nil {
		t.Fatal(err)
	}
	if string(f.files["/Report.txt"]) != "r" {
		t.Fatalf("files = %v", fileNames(f.files))
	}
}

func TestAFreshUploadThatFailsPartWayLeavesNoPartialFile(t *testing.T) {
	m := newMemFS()
	m.dirs["/in"] = true
	m.failWrite = func(p string) bool { return p == "/in/a.txt" }
	if err := uploadFile(t, m, "/in", "a.txt", "0123456789", false); err == nil {
		t.Fatal("the failed upload must be reported")
	}
	if data, ok := m.files["/in/a.txt"]; ok {
		t.Fatalf("a partial a.txt was left behind: %q", data)
	}
}
