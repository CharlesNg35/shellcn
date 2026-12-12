package filesystem

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// FileCopier copies one regular file inside the backend without routing it
// through a second open handle on the same connection (for example FTP, whose
// single control connection cannot read and write at once).
type FileCopier interface {
	CopyFile(ctx context.Context, src, dst string) error
}

// Symlinker recreates symbolic links, so a tree copy keeps links as links
// instead of following them.
type Symlinker interface {
	Symlink(ctx context.Context, target, link string) error
}

// Bounds for recursive copy and delete: a hostile or looping tree must not run
// forever.
var (
	copyMaxDepth   = 64
	copyMaxEntries = 100000
)

// checkTarget validates a copy or move of src to target and reports whether the
// target already exists. Replacing needs explicit consent.
func checkTarget(ctx context.Context, c Client, src, target string, overwrite bool) (os.FileInfo, error) {
	if target == src {
		return nil, fmt.Errorf("%w: %s is already in that folder", plugin.ErrInvalidInput, path.Base(src))
	}
	if strings.HasPrefix(target, src+"/") {
		return nil, fmt.Errorf("%w: cannot put the folder %s into itself", plugin.ErrInvalidInput, path.Base(src))
	}
	existing, err := lookup(ctx, c, target)
	if err != nil || existing == nil {
		return nil, err
	}
	if !overwrite {
		return nil, fmt.Errorf("%w: %s already exists in %s", plugin.ErrConflict, path.Base(target), path.Dir(target))
	}
	return existing, nil
}

// lookup returns nil, nil when p does not exist.
func lookup(ctx context.Context, c Client, p string) (os.FileInfo, error) {
	info, err := lstat(ctx, c, p)
	if err == nil {
		return info, nil
	}
	if mapped := mapClientError(c, err); errors.Is(mapped, plugin.ErrNotFound) {
		return nil, nil
	}
	return nil, mapClientError(c, err)
}

func isLink(info os.FileInfo) bool { return info.Mode()&fs.ModeSymlink != 0 }

type treeCopy struct {
	ctx     context.Context
	client  Client
	entries int
}

func (t *treeCopy) copy(src, dst string, depth int) error {
	if err := t.ctx.Err(); err != nil {
		return err
	}
	if depth > copyMaxDepth {
		return fmt.Errorf("%w: folders nest deeper than %d levels", plugin.ErrTooLarge, copyMaxDepth)
	}
	if t.entries++; t.entries > copyMaxEntries {
		return fmt.Errorf("%w: more than %d entries to copy", plugin.ErrTooLarge, copyMaxEntries)
	}
	info, err := lstat(t.ctx, t.client, src)
	if err != nil {
		return mapClientError(t.client, err)
	}
	switch {
	case isLink(info):
		return t.copyLink(src, dst)
	case info.IsDir():
		return t.copyDir(src, dst, depth)
	default:
		return t.copyFile(src, dst)
	}
}

func (t *treeCopy) copyDir(src, dst string, depth int) error {
	existing, err := lookup(t.ctx, t.client, dst)
	if err != nil {
		return err
	}
	if existing == nil {
		if err := t.client.Mkdir(t.ctx, dst); err != nil {
			return mapClientError(t.client, err)
		}
	} else if !existing.IsDir() {
		return fmt.Errorf("%w: %s exists and is not a folder", plugin.ErrConflict, dst)
	}
	children, err := t.client.ReadDir(t.ctx, src)
	if err != nil {
		return mapClientError(t.client, err)
	}
	for _, child := range children {
		if err := t.copy(joinRemote(src, child.Name()), joinRemote(dst, child.Name()), depth+1); err != nil {
			return err
		}
	}
	return nil
}

// copyLink keeps a link a link. Without link support a link to a file copies
// the file and a link to a folder is skipped, which is what keeps loops out.
func (t *treeCopy) copyLink(src, dst string) error {
	linker, canRead := t.client.(Linker)
	symlinker, canCreate := t.client.(Symlinker)
	if canRead && canCreate {
		target, err := linker.ReadLink(t.ctx, src)
		if err != nil {
			return mapClientError(t.client, err)
		}
		if existing, err := lookup(t.ctx, t.client, dst); err != nil {
			return err
		} else if existing != nil && !existing.IsDir() {
			if err := t.client.Remove(t.ctx, dst, false); err != nil {
				return mapClientError(t.client, err)
			}
		}
		return mapClientError(t.client, symlinker.Symlink(t.ctx, target, dst))
	}
	info, err := t.client.Stat(t.ctx, src)
	if err != nil || info.IsDir() {
		return nil
	}
	return t.copyFile(src, dst)
}

func (t *treeCopy) copyFile(src, dst string) error {
	if fc, ok := t.client.(FileCopier); ok {
		return mapClientError(t.client, fc.CopyFile(t.ctx, src, dst))
	}
	r, err := t.client.Open(t.ctx, src)
	if err != nil {
		return mapClientError(t.client, err)
	}
	defer func() { _ = r.Close() }()
	return mapClientError(t.client, t.client.Write(t.ctx, dst, r))
}

// removeTree deletes p and everything below it. Links are removed, never
// followed, so a link to a folder elsewhere leaves that folder untouched.
func removeTree(ctx context.Context, c Client, p string) error {
	count := 0
	var walk func(p string, depth int) error
	walk = func(p string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > copyMaxDepth {
			return fmt.Errorf("%w: folders nest deeper than %d levels", plugin.ErrTooLarge, copyMaxDepth)
		}
		children, err := c.ReadDir(ctx, p)
		if err != nil {
			return mapClientError(c, err)
		}
		for _, child := range children {
			if count++; count > copyMaxEntries {
				return fmt.Errorf("%w: more than %d entries to delete", plugin.ErrTooLarge, copyMaxEntries)
			}
			cp := joinRemote(p, child.Name())
			dir := child.IsDir() && !isLink(child)
			if dir {
				if err := walk(cp, depth+1); err != nil {
					return err
				}
			}
			if err := c.Remove(ctx, cp, dir); err != nil {
				return mapClientError(c, err)
			}
		}
		return nil
	}
	if err := walk(p, 0); err != nil {
		return err
	}
	return mapClientError(c, c.Remove(ctx, p, true))
}
