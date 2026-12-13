package execfs

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestWriteRefusesAFolderOrALinkToOne(t *testing.T) {
	run, root := localSh(t), tree(t)
	for _, name := range []string{"dir", "to-dir"} {
		for _, save := range []func(context.Context, Exec, string, io.Reader, int64) error{Write, Save} {
			err := save(context.Background(), run, filepath.Join(root, name), strings.NewReader("x"), 1)
			if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), "is a directory") {
				t.Fatalf("%s: err = %v, want a refusal saying it is a directory", name, err)
			}
		}
	}
	for _, dir := range []string{root, filepath.Join(root, "dir"), filepath.Join(root, "keep")} {
		leftovers(t, dir)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "keep")); len(entries) != 1 {
		t.Fatalf("keep now holds %d entries, want only the original", len(entries))
	}
}

func TestSaveEditsTheLinkTargetAndKeepsTheLink(t *testing.T) {
	run, root := localSh(t), tree(t)
	link := filepath.Join(root, "to-file")
	if err := Save(context.Background(), run, link, strings.NewReader("edited"), 6); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(b) != "edited" {
		t.Fatalf("target = %q, want the edit", b)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link must stay a link")
	}
	leftovers(t, root)
}

func inode(t *testing.T, p string) uint64 {
	t.Helper()
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return info.Sys().(*syscall.Stat_t).Ino
}

// withFailingChown plays a target where the file belongs to another user, so
// the replacement cannot be given its owner.
func withFailingChown(t *testing.T) Exec {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "chown"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := localSh(t)
	return func(ctx context.Context, argv []string, stdin io.Reader) ([]byte, error) {
		script := "PATH=" + bin + ":$PATH; " + argv[2]
		return run(ctx, append([]string{argv[0], argv[1], script}, argv[3:]...), stdin)
	}
}

func TestWriteKeepsTheOwnerByWritingInPlaceWhenItCannotChown(t *testing.T) {
	run, root := withFailingChown(t), tree(t)
	p := filepath.Join(root, "a.txt")
	before := inode(t, p)
	if err := Write(context.Background(), run, p, strings.NewReader("new"), 3); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Fatalf("content = %q", b)
	}
	if inode(t, p) != before {
		t.Fatal("the file was replaced by one the original owner may not own")
	}
	leftovers(t, root)
}

func TestWriteReportsWhyItFailed(t *testing.T) {
	run, root := localSh(t), tree(t)
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if os.Getuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	err := Write(context.Background(), run, filepath.Join(locked, "f"), strings.NewReader("x"), 1)
	if err == nil || strings.Contains(err.Error(), "not written completely") || !strings.Contains(strings.ToLower(err.Error()), "permission denied") {
		t.Fatalf("err = %v, want the permission error", err)
	}
}

func TestACancelledWriteLeavesNoTempFile(t *testing.T) {
	run, root := localSh(t), tree(t)
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write([]byte("partial"))
		time.Sleep(200 * time.Millisecond)
		cancel()
		// The transport stops reading once the exec is gone.
		_ = pw.CloseWithError(context.Canceled)
	}()
	if err := Write(ctx, run, filepath.Join(root, "a.txt"), pr, 100); err == nil {
		t.Fatal("a cancelled write must fail")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(b) != "a" {
		t.Fatalf("original = %q, want it untouched", b)
	}
	leftovers(t, root)
}
