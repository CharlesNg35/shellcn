package execfs

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestWritingInAFolderThatRefusesNewFilesUsesTheTempFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	run, root, tmp := localSh(t), t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(locked, "app.conf")
	if err := os.WriteFile(p, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	before := inode(t, p)

	if err := Write(context.Background(), run, p, strings.NewReader("upload"), 6); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if err := Save(context.Background(), run, p, strings.NewReader("saved"), 5); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := Save(context.Background(), run, p, strings.NewReader("cut"), 100); err == nil {
		t.Fatal("a short stream must fail")
	}
	if b, _ := os.ReadFile(p); string(b) != "saved" {
		t.Fatalf("content = %q, want the last complete save", b)
	}
	if info, _ := os.Stat(p); info.Mode().Perm() != 0o640 || inode(t, p) != before {
		t.Fatalf("mode %v / inode changed: the file must be rewritten in place", info.Mode().Perm())
	}
	leftovers(t, locked)
	leftovers(t, tmp)
}

// withFailingInPlaceCopy forces the in-place path and makes its copy fail,
// like a full disk part-way through.
func withFailingInPlaceCopy(t *testing.T) Exec {
	t.Helper()
	realCat, err := exec.LookPath("cat")
	if err != nil {
		t.Skip("no cat available")
	}
	bin := t.TempDir()
	for name, body := range map[string]string{
		"chown": "#!/bin/sh\ntouch " + bin + "/chowned\nexit 1\n",
		"cat":   "#!/bin/sh\nif [ -e " + bin + "/chowned ]; then echo 'No space left on device' >&2; exit 1; fi\nexec " + realCat + " \"$@\"\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run := localSh(t)
	return func(ctx context.Context, argv []string, stdin io.Reader) ([]byte, error) {
		script := "PATH=" + bin + ":$PATH; " + argv[2]
		return run(ctx, append([]string{argv[0], argv[1], script}, argv[3:]...), stdin)
	}
}

func TestAFailedInPlaceWriteKeepsTheCompleteCopyAndNamesIt(t *testing.T) {
	run, root := withFailingInPlaceCopy(t), tree(t)
	err := Save(context.Background(), run, filepath.Join(root, "a.txt"), strings.NewReader("complete"), 8)
	if err == nil {
		t.Fatal("a failed in-place write must fail")
	}
	kept := regexp.MustCompile(`/\S*\.shellcn-\S+`).FindString(err.Error())
	if kept == "" {
		t.Fatalf("err = %v, want it to name the kept copy", err)
	}
	if b, _ := os.ReadFile(kept); string(b) != "complete" {
		t.Fatalf("kept copy %s = %q", kept, b)
	}
	if !strings.Contains(err.Error(), "No space left on device") {
		t.Fatalf("err = %v, want the reason", err)
	}
}

func TestTheTempFileIsPrivateWhileContentStreamsIn(t *testing.T) {
	run, root := localSh(t), tree(t)
	p := filepath.Join(root, "a.txt")
	pr, pw := io.Pipe()
	modes := make(chan os.FileMode, 1)
	go func() {
		_, _ = pw.Write([]byte("par"))
		var seen os.FileMode = 0o777
		for range 100 {
			entries, _ := os.ReadDir(root)
			for _, e := range entries {
				if strings.Contains(e.Name(), ".shellcn-") {
					if info, err := e.Info(); err == nil {
						seen = info.Mode().Perm()
					}
				}
			}
			if seen != 0o777 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		modes <- seen
		_, _ = pw.Write([]byte("tial"))
		_ = pw.Close()
	}()
	if err := Write(context.Background(), run, p, pr, 7); err != nil {
		t.Fatal(err)
	}
	if mode := <-modes; mode&0o077 != 0 {
		t.Fatalf("temp mode while streaming = %v, want owner-only", mode)
	}
}

func TestAnUnusableTempFolderIsNamed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	run, root, tmp := localSh(t), t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(locked, "app.conf")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{locked, tmp} {
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	}
	err := Save(context.Background(), run, p, strings.NewReader("new"), 3)
	if err == nil || !strings.Contains(err.Error(), tmp) || !strings.Contains(err.Error(), "unchanged") {
		t.Fatalf("err = %v, want it to name the temp folder %s and say the file is unchanged", err, tmp)
	}
	if b, _ := os.ReadFile(p); string(b) != "old" {
		t.Fatalf("content = %q", b)
	}
}
