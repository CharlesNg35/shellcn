package sshsftp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func detailRows(t *testing.T, fs sftpFS, p string) map[string]string {
	t.Helper()
	sections, err := fs.Details(context.Background(), p)
	if err != nil {
		t.Fatalf("Details(%s): %v", p, err)
	}
	out := map[string]string{}
	for _, s := range sections {
		for _, r := range s.Rows {
			out[r.Label] = r.Value
		}
	}
	return out
}

func TestDetailsShowNumericOwnershipAndWhereALinkPoints(t *testing.T) {
	fs, dir := connectFS(t), t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}

	rows := detailRows(t, fs, file)
	if rows["Owner"] != fmt.Sprint(os.Getuid()) || rows["Group"] != fmt.Sprint(os.Getgid()) {
		t.Errorf("ownership = %q/%q, want the numeric ids", rows["Owner"], rows["Group"])
	}
	if rows["Accessed"] == "" {
		t.Errorf("rows = %v", rows)
	}
	if _, ok := rows["Link target"]; ok {
		t.Error("a plain file has no link target")
	}

	link := detailRows(t, fs, filepath.Join(dir, "link"))
	if link["Link target"] != file || link["Points to"] != "A file (5 bytes)" {
		t.Errorf("link rows = %v", link)
	}
	if got := detailRows(t, fs, filepath.Join(dir, "dangling"))["Points to"]; got != "Nothing (broken link)" {
		t.Errorf("dangling link points to %q", got)
	}
}
