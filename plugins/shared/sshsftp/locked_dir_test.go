package sshsftp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestSavingAWritableFileInAReadOnlyFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	srv := newSSHServer(t)
	t.Cleanup(srv.Close)
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	dir := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "app.conf")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	var write plugin.Route
	for _, r := range Routes("x", "sftp", false) {
		if r.ID == "x.sftp.write" {
			write = r
		}
	}
	_, err = write.Handle(plugin.NewRequestContext(context.Background(), plugin.User{}, sess, map[string]string{"path": p}, nil, []byte(`{"content":"new"}`)))
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Fatalf("content = %q", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("folder holds %d entries, want only the file", len(entries))
	}
}
