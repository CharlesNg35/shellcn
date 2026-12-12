package filesystem

import (
	"context"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTempNamesStayWithinTheNameLimit(t *testing.T) {
	long := strings.Repeat("é", 120) + ".txt"
	for _, suffix := range []string{tempSuffix, backupSuffix} {
		name := path.Base(tempSibling("/dir/"+long, suffix))
		if len(name) > 255 || !utf8.ValidString(name) || !strings.HasSuffix(name, suffix) {
			t.Fatalf("temp name %q (%d bytes)", name, len(name))
		}
	}
}

func TestOverwritingALongNameWorks(t *testing.T) {
	m := newMemFS()
	name := strings.Repeat("n", 250)
	m.files["/"+name] = []byte("old")
	m.failWrite = func(p string) bool { return len(path.Base(p)) > 255 }
	if err := uploadFile(t, m, "/", name, "new", true); err != nil {
		t.Fatal(err)
	}
	if string(m.files["/"+name]) != "new" {
		t.Fatal("not replaced")
	}
	noTempFiles(t, m.files)
}

func TestAFailedRestoreNamesTheBackup(t *testing.T) {
	m := newMemFS()
	m.dirs["/src"] = true
	m.files["/src/a.txt"] = []byte("new")
	m.files["/a.txt"] = []byte("old")
	m.renameHook = func(from, to string) error {
		if from == "/src/a.txt" || strings.HasSuffix(from, backupSuffix) {
			return os.ErrPermission
		}
		return nil
	}
	_, err := op(t, m, "move", nil, map[string]any{"paths": []string{"/src/a.txt"}, "destination": "/", "overwrite": true})
	if err == nil {
		t.Fatal("the failed move must be reported")
	}
	var backup string
	for p := range m.files {
		if strings.HasSuffix(p, backupSuffix) {
			backup = path.Base(p)
		}
	}
	if backup == "" || string(m.files["/"+backup]) != "old" || !strings.Contains(err.Error(), backup) {
		t.Fatalf("err = %v, backup = %q; the original must be kept and named", err, backup)
	}
}

// modeFS remembers permissions, like a real server.
type modeFS struct {
	*memFS
	modes map[string]fs.FileMode
}

func (m *modeFS) Filesystem() (Client, error) { return m, nil }

func (m *modeFS) Chmod(_ context.Context, p string, mode fs.FileMode) error {
	m.modes[p] = mode
	return nil
}

func (m *modeFS) Stat(ctx context.Context, p string) (os.FileInfo, error) {
	info, err := m.memFS.Stat(ctx, p)
	if err != nil || info.IsDir() {
		return info, err
	}
	mode, ok := m.modes[p]
	if !ok {
		mode = 0o644
	}
	return memInfo{name: info.Name(), size: info.Size(), mode: mode}, nil
}

func (m *modeFS) Rename(ctx context.Context, from, to string) error {
	if err := m.memFS.Rename(ctx, from, to); err != nil {
		return err
	}
	if mode, ok := m.modes[from]; ok {
		m.modes[to] = mode
		delete(m.modes, from)
	} else {
		delete(m.modes, to)
	}
	return nil
}

func TestReplacingKeepsTheFilePermissions(t *testing.T) {
	m := &modeFS{memFS: newMemFS(), modes: map[string]fs.FileMode{"/run.sh": 0o755}}
	m.files["/run.sh"] = []byte("old")
	if err := uploadFile(t, m, "/", "run.sh", "new", true); err != nil {
		t.Fatal(err)
	}
	if m.modes["/run.sh"] != 0o755 {
		t.Fatalf("mode = %v, want 0755 kept", m.modes["/run.sh"])
	}
}

func TestEditorSaveNeverTruncatesTheFileOnFailure(t *testing.T) {
	m := newMemFS()
	m.files["/notes.txt"] = []byte("original")
	m.failWrite = func(string) bool { return true }
	if _, err := op(t, m, "write", map[string]string{"path": "/notes.txt"}, map[string]any{"content": "edited text"}); err == nil {
		t.Fatal("the failed save must be reported")
	}
	if string(m.files["/notes.txt"]) != "original" {
		t.Fatalf("file = %q, want the original", m.files["/notes.txt"])
	}
	noTempFiles(t, m.files)
}

func TestEditorSaveThroughALinkEditsTheTargetAndKeepsTheLink(t *testing.T) {
	l := newLinkFS()
	l.dirs["/dotfiles"] = true
	l.files["/dotfiles/bashrc"] = []byte("old")
	l.links["/.bashrc"] = "dotfiles/bashrc"
	if _, err := op(t, l, "write", map[string]string{"path": "/.bashrc"}, map[string]any{"content": "new"}); err != nil {
		t.Fatal(err)
	}
	if l.links["/.bashrc"] != "dotfiles/bashrc" || string(l.files["/dotfiles/bashrc"]) != "new" {
		t.Fatalf("links = %v files = %v", l.links, fileNames(l.files))
	}
	noTempFiles(t, l.files)
}
