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
		return write(dst, true)
	}
	if a, ok := c.(AtomicWriter); ok && a.WritesAtomically() && !isLink(existing) {
		return write(dst, false)
	}
	tmp := tempSibling(dst)
	if err := write(tmp, true); err != nil {
		_ = c.Remove(ctx, tmp, false)
		return err
	}
	if err := replaceEntry(ctx, c, tmp, dst); err != nil {
		_ = c.Remove(ctx, tmp, false)
		return err
	}
	return nil
}

// replaceEntry renames from over to. Without an atomic rename the old entry is
// set aside first and put back when the rename fails, so nothing is lost.
func replaceEntry(ctx context.Context, c Client, from, to string) error {
	if r, ok := c.(Replacer); ok {
		if err := r.Replace(ctx, from, to); !errors.Is(err, plugin.ErrNotSupported) {
			return mapClientError(c, err)
		}
	}
	backup := tempSibling(to)
	if err := c.Rename(ctx, to, backup); err != nil {
		return mapClientError(c, err)
	}
	if err := c.Rename(ctx, from, to); err != nil {
		_ = c.Rename(ctx, backup, to)
		return mapClientError(c, err)
	}
	_ = c.Remove(ctx, backup, false)
	return nil
}

func writeTo(ctx context.Context, c Client, p string, r io.Reader, fresh bool) error {
	if w, ok := c.(ExclusiveWriter); ok && fresh {
		return w.WriteNew(ctx, p, r)
	}
	return c.Write(ctx, p, r)
}

func tempSibling(p string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return joinRemote(path.Dir(p), "."+path.Base(p)+".shellcn-"+hex.EncodeToString(b[:])+".tmp")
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
