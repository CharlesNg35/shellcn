package sshsftp

import (
	"context"
	"fmt"
	"os"

	"github.com/pkg/sftp"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
)

// Details shows what SFTP v3 carries beyond the listing: the numeric owner
// and group beside their names, the access time, and where a link points and
// what it reaches. Mode and modification time are already in the entry.
func (f sftpFS) Details(ctx context.Context, p string) ([]filesystem.DetailSection, error) {
	info, err := f.c.Lstat(p)
	if err != nil {
		return nil, err
	}
	var rows filesystem.Rows
	if stat, ok := info.Sys().(*sftp.FileStat); ok {
		users, groups := f.OwnerNames(ctx)
		rows.Add("Owner", filesystem.IDName(int(stat.UID), users[int(stat.UID)]))
		rows.Add("Group", filesystem.IDName(int(stat.GID), groups[int(stat.GID)]))
		if stat.Atime != 0 {
			rows.Time("Accessed", stat.AccessTime())
		}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if target, err := f.c.ReadLink(p); err == nil {
			rows.Mono("Link target", target)
		}
		if to, err := f.c.Stat(p); err == nil {
			rows.Add("Points to", kind(to))
		} else {
			rows.Add("Points to", "Nothing (broken link)")
		}
	}
	return rows.Section("SFTP"), nil
}

func kind(info os.FileInfo) string {
	if info.IsDir() {
		return "A folder"
	}
	return fmt.Sprintf("A file (%d bytes)", info.Size())
}

var _ filesystem.Detailer = sftpFS{}
