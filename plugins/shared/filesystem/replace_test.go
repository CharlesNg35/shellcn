package filesystem

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestTempNamesStayWithinTheNameLimit(t *testing.T) {
	long := strings.Repeat("é", 120) + ".txt"
	for _, suffix := range []string{TempSuffix, backupSuffix} {
		name := path.Base(TempSibling("/dir/"+long, suffix))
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
	m.renameHook = func(from, _ string) error {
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

// ownerFS records owners like a server where the session may not hand a
// file to another user.
type ownerFS struct {
	*modeFS
	owners  map[string][2]int
	canGive bool
	renamed []string
}

func (o *ownerFS) Filesystem() (Client, error) { return o, nil }

func (o *ownerFS) Owner(info os.FileInfo) (int, int, bool) {
	owner, ok := o.owners["/"+info.Name()]
	return owner[0], owner[1], ok
}

func (o *ownerFS) Chown(_ context.Context, p string, uid, gid int) error {
	if !o.canGive {
		return os.ErrPermission
	}
	o.owners[p] = [2]int{uid, gid}
	return nil
}

func (o *ownerFS) Rename(ctx context.Context, from, to string) error {
	o.renamed = append(o.renamed, from+"->"+to)
	if err := o.modeFS.Rename(ctx, from, to); err != nil {
		return err
	}
	o.owners[to] = o.owners[from]
	delete(o.owners, from)
	return nil
}

func TestReplacingKeepsTheOwner(t *testing.T) {
	for _, canGive := range []bool{true, false} {
		o := &ownerFS{modeFS: &modeFS{memFS: newMemFS(), modes: map[string]fs.FileMode{}}, owners: map[string][2]int{"/app.conf": {999, 999}}, canGive: canGive}
		o.files["/app.conf"] = []byte("old")
		if err := uploadFile(t, o, "/", "app.conf", "new", true); err != nil {
			t.Fatal(err)
		}
		if string(o.files["/app.conf"]) != "new" || o.owners["/app.conf"] != [2]int{999, 999} {
			t.Fatalf("canGive=%v: content %q owner %v, want the new content owned by 999:999", canGive, o.files["/app.conf"], o.owners["/app.conf"])
		}
		noTempFiles(t, o.files)
	}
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

// blindLinkFS sees links but cannot read where they point, like FTP or SMB.
type blindLinkFS struct {
	Client
	Lstater
	plugin.Session
}

func (b blindLinkFS) Filesystem() (Client, error) { return b, nil }

func TestEditorSaveThroughALinkItCannotReadStillKeepsTheLink(t *testing.T) {
	l := newLinkFS()
	l.files["/real.conf"] = []byte("old")
	l.links["/app.conf"] = "/real.conf"
	b := blindLinkFS{Client: l, Lstater: l, Session: l}
	if _, err := op(t, b, "write", map[string]string{"path": "/app.conf"}, map[string]any{"content": "new"}); err != nil {
		t.Fatal(err)
	}
	if l.links["/app.conf"] != "/real.conf" || string(l.files["/real.conf"]) != "new" {
		t.Fatalf("links = %v real = %q, want the target edited and the link kept", l.links, l.files["/real.conf"])
	}
}

// lockedDirFS is a folder whose files may be rewritten but where no new file
// may be created, like a 0555 folder holding a 0644 file.
type lockedDirFS struct {
	*memFS
}

func (l lockedDirFS) Filesystem() (Client, error) { return l, nil }

func (l lockedDirFS) Write(ctx context.Context, p string, r io.Reader) error {
	if _, ok := l.files[p]; !ok {
		return os.ErrPermission
	}
	return l.memFS.Write(ctx, p, r)
}

func TestSavingInAFolderThatRefusesNewFilesWritesInPlace(t *testing.T) {
	l := lockedDirFS{newMemFS()}
	l.files["/app.conf"] = []byte("old")
	if _, err := op(t, l, "write", map[string]string{"path": "/app.conf"}, map[string]any{"content": "new"}); err != nil {
		t.Fatalf("editor save: %v", err)
	}
	if string(l.files["/app.conf"]) != "new" {
		t.Fatalf("content = %q", l.files["/app.conf"])
	}
	if err := uploadFile(t, l, "/", "app.conf", "upload", true); err != nil {
		t.Fatalf("overwrite upload: %v", err)
	}
	if string(l.files["/app.conf"]) != "upload" {
		t.Fatalf("content = %q", l.files["/app.conf"])
	}
	noTempFiles(t, l.files)
}

func TestAFailedInPlaceCopyKeepsTheCompleteTempAndNamesIt(t *testing.T) {
	o := &ownerFS{modeFS: &modeFS{memFS: newMemFS(), modes: map[string]fs.FileMode{}}, owners: map[string][2]int{"/app.conf": {999, 999}}}
	o.files["/app.conf"] = []byte("old")
	o.failWrite = func(p string) bool { return p == "/app.conf" }
	err := uploadFile(t, o, "/", "app.conf", "complete", true)
	if err == nil {
		t.Fatal("a failed in-place copy must fail")
	}
	var kept string
	for p, data := range o.files {
		if strings.Contains(p, ".shellcn-") {
			kept = p
			if string(data) != "complete" {
				t.Fatalf("kept copy = %q", data)
			}
		}
	}
	if kept == "" || !strings.Contains(err.Error(), path.Base(kept)) {
		t.Fatalf("err = %v, kept = %q: want the complete copy kept and named", err, kept)
	}
}

// streamWatchFS records the temp file's permissions while content streams in.
type streamWatchFS struct {
	*modeFS
	modeWhileStreaming map[string]fs.FileMode
}

func (s *streamWatchFS) Filesystem() (Client, error) { return s, nil }

func (s *streamWatchFS) Write(ctx context.Context, p string, r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if len(data) > 0 && strings.Contains(p, ".shellcn-") {
		mode, ok := s.modes[p]
		if !ok {
			mode = 0o644
		}
		s.modeWhileStreaming[p] = mode
	}
	return s.modeFS.Write(ctx, p, bytes.NewReader(data))
}

func TestNewContentIsPrivateWhileItStreamsIntoTheTempFile(t *testing.T) {
	s := &streamWatchFS{modeFS: &modeFS{memFS: newMemFS(), modes: map[string]fs.FileMode{"/secret.conf": 0o640}}, modeWhileStreaming: map[string]fs.FileMode{}}
	s.files["/secret.conf"] = []byte("old")
	if _, err := op(t, s, "write", map[string]string{"path": "/secret.conf"}, map[string]any{"content": "new"}); err != nil {
		t.Fatal(err)
	}
	if len(s.modeWhileStreaming) != 1 {
		t.Fatalf("streamed into %v, want one temp file", s.modeWhileStreaming)
	}
	for p, mode := range s.modeWhileStreaming {
		if mode&0o077 != 0 {
			t.Fatalf("%s was %v while the content streamed in, want it private", p, mode)
		}
	}
	if s.modes["/secret.conf"] != 0o640 || string(s.files["/secret.conf"]) != "new" {
		t.Fatalf("mode %v content %q, want the original mode and the new content", s.modes["/secret.conf"], s.files["/secret.conf"])
	}
	noTempFiles(t, s.files)
}
