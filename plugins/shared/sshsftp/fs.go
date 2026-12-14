package sshsftp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/pkg/sftp"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// sftpFS adapts an SFTP client to the shared file browser handlers.
type sftpFS struct {
	c        *sftp.Client
	names    *filesystem.IDNames
	listings *filesystem.Snapshots
}

func (f sftpFS) ListingSnapshots() *filesystem.Snapshots { return f.listings }

func resolveFS(rc *plugin.RequestContext) (filesystem.Client, error) {
	s, err := Unwrap(rc.Session)
	if err != nil {
		return nil, err
	}
	c, err := s.Filesystem()
	if err != nil {
		return nil, err
	}
	return sftpFS{c: c, names: &s.names, listings: &s.listings}, nil
}

func (f sftpFS) Home(context.Context) (string, error) {
	if home, err := f.c.RealPath("."); err == nil && home != "" {
		return home, nil
	}
	if home, err := f.c.Getwd(); err == nil && home != "" {
		return home, nil
	}
	return "", fmt.Errorf("%w: resolve home directory", plugin.ErrUnavailable)
}

func (f sftpFS) ReadDir(ctx context.Context, p string) ([]os.FileInfo, error) {
	return f.c.ReadDirContext(ctx, p)
}

func (f sftpFS) Stat(_ context.Context, p string) (os.FileInfo, error) {
	return f.c.Stat(p)
}

func (f sftpFS) Lstat(_ context.Context, p string) (os.FileInfo, error) {
	return f.c.Lstat(p)
}

func (f sftpFS) ReadLink(_ context.Context, p string) (string, error) {
	return f.c.ReadLink(p)
}

func (f sftpFS) Open(_ context.Context, p string) (io.ReadCloser, error) {
	return f.c.Open(p)
}

func (f sftpFS) OpenSeeker(_ context.Context, p string) (io.ReadSeekCloser, error) {
	return f.c.Open(p)
}

func (f sftpFS) Write(_ context.Context, p string, r io.Reader) error {
	return f.write(p, r, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
}

// WriteNew refuses to replace a file created since the existence check.
// OpenSSH reports a collision as a generic failure, so an existing path is
// checked to tell the race apart from other errors.
func (f sftpFS) WriteNew(_ context.Context, p string, r io.Reader) error {
	err := f.write(p, r, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil && !errors.Is(err, os.ErrExist) {
		if _, statErr := f.c.Lstat(p); statErr == nil {
			return fmt.Errorf("create %s: %w", p, os.ErrExist)
		}
	}
	return err
}

// Replace renames over the destination atomically when the server offers
// posix-rename; plain SFTP rename refuses an existing target.
func (f sftpFS) Replace(_ context.Context, from, to string) error {
	if _, ok := f.c.HasExtension("posix-rename@openssh.com"); !ok {
		return plugin.ErrNotSupported
	}
	return f.c.PosixRename(from, to)
}

func (f sftpFS) write(p string, r io.Reader, flags int) error {
	dst, err := f.c.OpenFile(p, flags)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dst, r)
	closeErr := dst.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func (f sftpFS) Mkdir(_ context.Context, p string) error {
	return f.c.Mkdir(p)
}

func (f sftpFS) Rename(_ context.Context, from, to string) error {
	return f.c.Rename(from, to)
}

func (f sftpFS) Remove(_ context.Context, p string, isDir bool) error {
	if isDir {
		return f.c.RemoveDirectory(p)
	}
	return f.c.Remove(p)
}

func (f sftpFS) Chmod(_ context.Context, p string, mode fs.FileMode) error {
	return f.c.Chmod(p, mode)
}

func (f sftpFS) Symlink(_ context.Context, target, link string) error {
	return f.c.Symlink(target, link)
}

func (f sftpFS) Owner(info os.FileInfo) (int, int, bool) {
	stat, ok := info.Sys().(*sftp.FileStat)
	if !ok {
		return 0, 0, false
	}
	return int(stat.UID), int(stat.GID), true
}

func (f sftpFS) Chown(_ context.Context, p string, uid, gid int) error {
	return f.c.Chown(p, uid, gid)
}

// OwnerNames reads the server's account files over SFTP, since SFTP v3 sends
// only numeric ids. The session caches them for its lifetime.
func (f sftpFS) OwnerNames(ctx context.Context) (map[int]string, map[int]string) {
	if f.names == nil {
		return nil, nil
	}
	return f.names.Load(ctx, f.Open)
}

var _ filesystem.Chowner = sftpFS{}

var _ filesystem.OwnerNamer = sftpFS{}

// MapError names the SFTP v5+ status codes for a full disk or quota, which
// the shared mapping cannot see in the message text.
func (f sftpFS) MapError(err error) error {
	var status *sftp.StatusError
	if errors.As(err, &status) {
		switch status.Code {
		case sshFxNoSpaceOnFilesystem, sshFxQuotaExceeded:
			return filesystem.NoSpace()
		}
	}
	return nil
}

const (
	sshFxNoSpaceOnFilesystem = 14
	sshFxQuotaExceeded       = 15
)
