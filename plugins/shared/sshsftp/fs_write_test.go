package sshsftp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func connectFS(t *testing.T) sftpFS {
	t.Helper()
	srv := newSSHServer(t)
	t.Cleanup(srv.Close)
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	c, err := sess.(*Session).Filesystem()
	if err != nil {
		t.Fatal(err)
	}
	return sftpFS{c: c}
}

func TestWriteNewRefusesAFileThatAlreadyExists(t *testing.T) {
	fs, dir := connectFS(t), t.TempDir()
	ctx := context.Background()
	p := filepath.Join(dir, "a.txt")
	if err := fs.WriteNew(ctx, p, strings.NewReader("first")); err != nil {
		t.Fatal(err)
	}
	if err := fs.WriteNew(ctx, p, strings.NewReader("second")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("err = %v, want os.ErrExist so the race reports a conflict", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "first" {
		t.Fatalf("content = %q", b)
	}
}

func TestReplaceSwapsALinkForTheFileWithoutTouchingItsTarget(t *testing.T) {
	fs, dir := connectFS(t), t.TempDir()
	target := filepath.Join(dir, "secret")
	link := filepath.Join(dir, "foo")
	tmp := filepath.Join(dir, "new")
	for p, data := range map[string]string{target: "secret", tmp: "new"} {
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := fs.Replace(context.Background(), tmp, link); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "secret" {
		t.Fatal("replace wrote through the link")
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("link was not replaced: %v %v", info, err)
	}
}
