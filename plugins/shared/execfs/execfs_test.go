package execfs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// localSh runs the scripts against a real shell and filesystem, the closest
// stand-in for a container without one.
func localSh(t *testing.T) Exec {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh available")
	}
	return func(ctx context.Context, argv []string, stdin io.Reader) ([]byte, error) {
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Stdin = stdin
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return out, errors.New(strings.TrimSpace(stderr.String()))
		}
		return out, nil
	}
}

func tree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "dir", "sub"), 0o755))
	must(os.WriteFile(filepath.Join(root, "dir", "sub", "f.txt"), []byte("f"), 0o644))
	must(os.Mkdir(filepath.Join(root, "empty"), 0o755))
	must(os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644))
	must(os.Mkdir(filepath.Join(root, "keep"), 0o755))
	must(os.WriteFile(filepath.Join(root, "keep", "precious"), []byte("p"), 0o644))
	must(os.Symlink(filepath.Join(root, "keep"), filepath.Join(root, "to-dir")))
	must(os.Symlink(filepath.Join(root, "a.txt"), filepath.Join(root, "to-file")))
	must(os.Symlink(filepath.Join(root, "keep"), filepath.Join(root, "dir", "link")))
	return root
}

func TestListMarksLinkedFoldersNavigable(t *testing.T) {
	run, root := localSh(t), tree(t)
	entries, err := List(context.Background(), run, root)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]filesystem.FileEntry{}
	for _, e := range entries {
		byName[e.Name] = e
	}
	if e := byName["to-dir"]; !e.IsDir || e.Symlink == "" {
		t.Fatalf("link to folder: %+v", e)
	}
	if e := byName["to-file"]; e.IsDir || e.Symlink == "" {
		t.Fatalf("link to file: %+v", e)
	}
	if e := byName["a.txt"]; e.IsDir || e.Size != 1 {
		t.Fatalf("file: %+v", e)
	}
}

func TestParseLsHandlesDirsSymlinksAndSizes(t *testing.T) {
	out := strings.Join([]string{
		"total 12",
		"drwxr-xr-x 2 root root 4096 Jan  1 00:00 .",
		"drwxr-xr-x 3 root root 4096 Jan  1 00:00 ..",
		"-rw-r--r-- 1 root root 1234 Jan  1 00:00 app.log",
		"drwxr-xr-x 2 root root 4096 Jan  1 00:00 data",
		"lrwxrwxrwx 1 root root    7 Jan  1 00:00 link -> app.log",
	}, "\n")
	byName := map[string]filesystem.FileEntry{}
	for _, e := range ParseLs("/srv", out) {
		byName[e.Name] = e
	}
	if len(byName) != 3 {
		t.Fatalf("parsed %d entries, want 3: %+v", len(byName), byName)
	}
	if f := byName["app.log"]; f.IsDir || f.Size != 1234 || f.Path != "/srv/app.log" {
		t.Fatalf("app.log entry = %+v", f)
	}
	if !byName["data"].IsDir || byName["link"].Symlink != "app.log" {
		t.Fatalf("dir/link entries = %+v", byName)
	}
}

func TestParseLsHandlesDeviceFiles(t *testing.T) {
	out := strings.Join([]string{
		"crw-rw-rw- 1 root root 1, 3 Jan  1 00:00 null",
		"brw-rw---- 1 root disk 8, 0 Jan  1 00:00 sda",
		"-rw-r--r-- 1 root root 12 Jan  1 00:00 my file.txt",
	}, "\n")
	byName := map[string]filesystem.FileEntry{}
	for _, e := range ParseLs("/dev", out) {
		byName[e.Name] = e
	}
	if len(byName) != 3 || byName["null"].Path != "/dev/null" || byName["sda"].Size != 0 {
		t.Fatalf("device entries misparsed: %+v", byName)
	}
	if byName["my file.txt"].Size != 12 {
		t.Fatalf("regular entry misparsed: %+v", byName["my file.txt"])
	}
}

func TestMkdirAndRenameNeverClobber(t *testing.T) {
	run, root := localSh(t), tree(t)
	ctx := context.Background()
	if err := Mkdir(ctx, run, filepath.Join(root, "a.txt")); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("mkdir over a file: %v", err)
	}
	if err := Mkdir(ctx, run, filepath.Join(root, "new")); err != nil {
		t.Fatal(err)
	}
	if err := Rename(ctx, run, filepath.Join(root, "a.txt"), filepath.Join(root, "dir")); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("rename onto a folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "a.txt")); err != nil {
		t.Fatal("refused rename moved the file")
	}
	if err := Rename(ctx, run, filepath.Join(root, "a.txt"), filepath.Join(root, "b.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteNeedsConsentForNonEmptyFoldersAndNeverFollowsLinks(t *testing.T) {
	run, root := localSh(t), tree(t)
	ctx := context.Background()
	err := Delete(ctx, run, filepath.Join(root, "dir"), false)
	if !errors.Is(err, plugin.ErrConflict) || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("non-recursive delete of a full folder: %v", err)
	}
	if err := Delete(ctx, run, filepath.Join(root, "empty"), false); err != nil {
		t.Fatalf("empty folder: %v", err)
	}
	if err := Delete(ctx, run, filepath.Join(root, "to-dir"), false); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := Delete(ctx, run, filepath.Join(root, "dir"), true); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"dir", "empty", "to-dir"} {
		if _, err := os.Lstat(filepath.Join(root, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s still exists", gone)
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "keep", "precious")); err != nil || string(b) != "p" {
		t.Fatal("delete followed a link into its target")
	}
}

func TestDeletePathNeedsAnExplicitPathBelowRoot(t *testing.T) {
	for _, raw := range []string{"", " ", ".", "~", "~/", "/", "//", "/.", "/a/.."} {
		if _, err := DeletePath(raw); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("DeletePath(%q) err = %v, want a refusal", raw, err)
		}
	}
	for raw, want := range map[string]string{"/tmp/x": "/tmp/x", "tmp/x/": "/tmp/x", "/a/../b": "/b"} {
		if got, err := DeletePath(raw); err != nil || got != want {
			t.Fatalf("DeletePath(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
}

func TestDeleteRefusesTheRootEvenWhenCalledDirectly(t *testing.T) {
	ran := false
	run := func(context.Context, []string, io.Reader) ([]byte, error) { ran = true; return nil, nil }
	if err := Delete(context.Background(), run, "/", true); !errors.Is(err, plugin.ErrInvalidInput) || ran {
		t.Fatalf("Delete(/) err = %v ran = %v", err, ran)
	}
}

func TestCheckUploadAsksBeforeReplacing(t *testing.T) {
	run, root := localSh(t), tree(t)
	ctx := context.Background()
	err := CheckUpload(ctx, run, root, []string{"a.txt", "new.txt"}, false)
	if !errors.Is(err, plugin.ErrConflict) || !strings.Contains(err.Error(), "a.txt") {
		t.Fatalf("existing file: %v", err)
	}
	if err := CheckUpload(ctx, run, root, []string{"a.txt"}, true); err != nil {
		t.Fatalf("confirmed overwrite: %v", err)
	}
	if err := CheckUpload(ctx, run, root, []string{"dir"}, true); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("a folder is never replaced by a file: %v", err)
	}
	if err := CheckUpload(ctx, run, root, []string{"fresh.txt"}, false); err != nil {
		t.Fatal(err)
	}
}

func leftovers(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".shellcn-") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestWriteReplacesALinkInsteadOfWritingThroughIt(t *testing.T) {
	run, root := localSh(t), tree(t)
	link := filepath.Join(root, "to-file")
	if err := Write(context.Background(), run, link, strings.NewReader("new"), 3); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(b) != "a" {
		t.Fatal("the write went through the link")
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("the link was not replaced by the file")
	}
	leftovers(t, root)
}

func TestWriteKeepsPermissionsAndNeverTruncatesOnAShortStream(t *testing.T) {
	run, root := localSh(t), tree(t)
	script := filepath.Join(root, "run.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(context.Background(), run, script, strings.NewReader("echo new\n"), 9); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(script); info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v, want 0755 kept", info.Mode().Perm())
	}
	// A stream that ends early (a dropped upload) must not replace the file.
	err := Write(context.Background(), run, script, strings.NewReader("ech"), 9)
	if err == nil {
		t.Fatal("a short stream must fail")
	}
	if b, _ := os.ReadFile(script); string(b) != "echo new\n" {
		t.Fatalf("file = %q, want it untouched", b)
	}
	leftovers(t, root)
}
