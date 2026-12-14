package filesystem

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Replacer renames over an existing entry in one step. Like rename(2) it
// replaces a link at the destination instead of following it.
type Replacer interface {
	Replace(ctx context.Context, from, to string) error
}

// ExclusiveWriter creates a file only when nothing exists at the path yet. The
// existence checks before a write are best effort; this closes the gap where
// the server supports it.
type ExclusiveWriter interface {
	WriteNew(ctx context.Context, p string, r io.Reader) error
}

// ErrCreateNotExclusive is what WriteNew returns when the server rejected the
// exclusive create itself and stored nothing. The body was consumed, so the
// caller writes again; the backend then falls back to a checked create.
var ErrCreateNotExclusive = errors.New("the server does not support exclusive create")

// ExclusiveCreator reports whether WriteNew still creates exclusively on this
// connection, or has fallen back to a checked create.
type ExclusiveCreator interface {
	CreatesExclusively() bool
}

// createsExclusively is false for a backend that fell back to checked creates.
func createsExclusively(c Client) bool {
	e, ok := c.(ExclusiveCreator)
	return !ok || e.CreatesExclusively()
}

// writeFresh runs a fresh write, once more if the backend just learned that
// it cannot create exclusively.
func writeFresh(p string, write func(p string, fresh bool) error) error {
	err := write(p, true)
	if errors.Is(err, ErrCreateNotExclusive) {
		err = write(p, true)
	}
	return err
}

// AtomicWriter marks a backend whose Write swaps the content in only once all
// of it has arrived (object stores), so replacing needs no temporary copy.
type AtomicWriter interface {
	WritesAtomically() bool
}

// putFile writes dst. An existing file, or a link, is replaced only after the
// new content arrived in full under a temporary name, so a failed transfer
// never truncates the original or writes through a link.
func putFile(ctx context.Context, c Client, dst string, existing os.FileInfo, write func(p string, fresh bool) error) error {
	if existing == nil {
		return writeFresh(dst, write)
	}
	if a, ok := c.(AtomicWriter); ok && a.WritesAtomically() && !isLink(existing) {
		return write(dst, false)
	}
	tmp := TempSibling(dst, TempSuffix)
	regular := existing.Mode().IsRegular() && !isLink(existing)
	err := createPrivate(ctx, c, tmp, regular)
	if err == nil {
		err = write(tmp, false)
	}
	if err != nil {
		_ = c.Remove(ctx, tmp, false)
		if regular && errors.Is(mapClientError(c, err), plugin.ErrForbidden) {
			// The folder refuses new files but the file itself may be
			// writable: rewrite it in place, as an editor does.
			return write(dst, false)
		}
		return err
	}
	keepMode(ctx, c, tmp, existing)
	if !keepOwner(ctx, c, tmp, existing) {
		return copyInPlace(ctx, c, tmp, dst)
	}
	if err := replaceEntry(ctx, c, tmp, dst); err != nil {
		_ = c.Remove(ctx, tmp, false)
		return err
	}
	return nil
}

// createPrivate creates the empty temp file and, where the backend has
// permissions, makes it owner-only before any content streams in, so the
// new content of a private file is never readable by others on the way.
func createPrivate(ctx context.Context, c Client, tmp string, regular bool) error {
	if err := writeTo(ctx, c, tmp, strings.NewReader(""), true); err != nil {
		return err
	}
	if ch, ok := c.(Chmodder); ok && regular {
		_ = ch.Chmod(ctx, tmp, 0o600)
	}
	return nil
}

// Chowner is implemented by backends whose files have owners. Replacing a file
// must keep its owner, or a service may no longer read its own config.
type Chowner interface {
	Owner(info os.FileInfo) (uid, gid int, ok bool)
	Chown(ctx context.Context, p string, uid, gid int) error
}

// keepOwner gives the replacement the original's owner and reports whether
// it could.
func keepOwner(ctx context.Context, c Client, p string, existing os.FileInfo) bool {
	ch, ok := c.(Chowner)
	if !ok || isLink(existing) || !existing.Mode().IsRegular() {
		return true
	}
	uid, gid, known := ch.Owner(existing)
	if !known {
		return true
	}
	return ch.Chown(ctx, p, uid, gid) == nil
}

// copyInPlace writes the finished temporary copy over dst itself, so the file
// keeps its owner and inode. A failure part-way (lost connection, full disk,
// quota) can leave dst partial, so the complete copy is then kept and named.
func copyInPlace(ctx context.Context, c Client, tmp, dst string) error {
	src, err := c.Open(ctx, tmp)
	if err != nil {
		_ = c.Remove(ctx, tmp, false)
		return mapClientError(c, err)
	}
	err = c.Write(ctx, dst, src)
	_ = src.Close()
	if err != nil {
		return fmt.Errorf("%w: %s could not be rewritten (%v); the complete new content is kept as %s in the same folder",
			plugin.ErrUnavailable, path.Base(dst), err, path.Base(tmp)) //nolint:errorlint // the content is kept, so this is unavailable whatever the rename failed with
	}
	_ = c.Remove(ctx, tmp, false)
	return nil
}

// keepMode gives a replacement the permissions of the file it replaces, so
// saving a script does not drop its execute bit.
func keepMode(ctx context.Context, c Client, p string, existing os.FileInfo) {
	if ch, ok := c.(Chmodder); ok && !isLink(existing) && existing.Mode().IsRegular() {
		_ = ch.Chmod(ctx, p, existing.Mode().Perm())
	}
}

// replaceEntry renames from over to. Without an atomic rename the old entry is
// set aside under a backup name first and put back when the rename fails, so
// nothing is lost; if even that fails the error names the backup.
func replaceEntry(ctx context.Context, c Client, from, to string) error {
	if r, ok := c.(Replacer); ok {
		if err := r.Replace(ctx, from, to); !errors.Is(err, plugin.ErrNotSupported) {
			return mapClientError(c, err)
		}
	}
	backup := TempSibling(to, backupSuffix)
	if err := c.Rename(ctx, to, backup); err != nil {
		return mapClientError(c, err)
	}
	if err := c.Rename(ctx, from, to); err != nil {
		mapped := mapClientError(c, err)
		if restoreErr := c.Rename(ctx, backup, to); restoreErr != nil {
			return fmt.Errorf("%w (the original %s is kept as %s)", mapped, path.Base(to), path.Base(backup))
		}
		return mapped
	}
	_ = c.Remove(ctx, backup, false)
	return nil
}

// writeTo writes p; a fresh file whose write fails part-way (a full disk, a
// dropped connection) is removed, so no truncated copy is left looking whole.
// A fresh write refused because the name is taken leaves that file alone.
func writeTo(ctx context.Context, c Client, p string, r io.Reader, fresh bool) error {
	var err error
	if w, ok := c.(ExclusiveWriter); ok && fresh {
		err = w.WriteNew(ctx, p, r)
	} else {
		err = c.Write(ctx, p, r)
	}
	if err != nil && fresh && !errors.Is(err, os.ErrExist) && !errors.Is(mapClientError(c, err), plugin.ErrConflict) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = c.Remove(cleanup, p, false)
	}
	return err
}

const (
	TempSuffix   = ".shellcn-tmp"
	backupSuffix = ".shellcn-backup"
	// Leaves room for the dot, the random part and the suffix under the usual
	// 255-byte name limit.
	tempBaseLimit = 200
)

// TempSibling names a hidden file next to p for content that is not in place
// yet; suffix is TempSuffix or the backup suffix.
func TempSibling(p, suffix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	base := path.Base(p)
	if len(base) > tempBaseLimit {
		base = base[:tempBaseLimit]
		for !utf8.ValidString(base) {
			base = base[:len(base)-1]
		}
	}
	return joinRemote(path.Dir(p), "."+base+"."+hex.EncodeToString(b[:])+suffix)
}

// partial keeps the cause of a failed batch and says how far it got, so the
// user knows what is already in place.
func partial(verb string, done, total int, name string, incomplete bool, err error) error {
	if done == 0 && !incomplete {
		return err
	}
	msg := fmt.Sprintf("partially %s %d of %d items", verb, done, total)
	if incomplete {
		msg += "; " + name + " is incomplete"
	}
	return fmt.Errorf("%w (%s)", err, msg)
}
