package filesystem

import (
	"context"
	"io"
	"os"
	"path"
	"sort"
	"strings"
)

// linkFS adds symlinks to memFS. Paths that pass through a link resolve to its
// target, the way a real filesystem would.
type linkFS struct {
	*memFS
	links map[string]string
}

func newLinkFS() *linkFS {
	return &linkFS{memFS: newMemFS(), links: map[string]string{}}
}

func (l *linkFS) Filesystem() (Client, error) { return l, nil }

func (l *linkFS) resolve(p string) string {
	for range 32 {
		changed := false
		for link, target := range l.links {
			if !strings.HasPrefix(target, "/") {
				target = path.Join(path.Dir(link), target)
			}
			if p == link {
				p, changed = target, true
			} else if strings.HasPrefix(p, link+"/") {
				p, changed = target+strings.TrimPrefix(p, link), true
			}
		}
		if !changed {
			return p
		}
	}
	return p
}

func (l *linkFS) parentResolved(p string) string {
	return joinRemote(l.resolve(path.Dir(p)), path.Base(p))
}

func (l *linkFS) Stat(ctx context.Context, p string) (os.FileInfo, error) {
	return l.memFS.Stat(ctx, l.resolve(p))
}

func (l *linkFS) Lstat(ctx context.Context, p string) (os.FileInfo, error) {
	p = l.parentResolved(p)
	if _, ok := l.links[p]; ok {
		return memInfo{name: path.Base(p), link: true}, nil
	}
	return l.memFS.Stat(ctx, p)
}

func (l *linkFS) ReadLink(_ context.Context, p string) (string, error) {
	target, ok := l.links[l.parentResolved(p)]
	if !ok {
		return "", os.ErrInvalid
	}
	return target, nil
}

func (l *linkFS) Symlink(_ context.Context, target, link string) error {
	l.links[l.parentResolved(link)] = target
	return nil
}

func (l *linkFS) ReadDir(ctx context.Context, p string) ([]os.FileInfo, error) {
	dir := l.resolve(p)
	infos, err := l.memFS.ReadDir(ctx, dir)
	if err != nil {
		return nil, err
	}
	for link := range l.links {
		if path.Dir(link) == dir {
			infos = append(infos, memInfo{name: path.Base(link), link: true})
		}
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].Name() < infos[j].Name() })
	return infos, nil
}

func (l *linkFS) Open(ctx context.Context, p string) (io.ReadCloser, error) {
	return l.memFS.Open(ctx, l.resolve(p))
}

// Write follows a final link, like open(2) with O_TRUNC.
func (l *linkFS) Write(ctx context.Context, p string, r io.Reader) error {
	return l.memFS.Write(ctx, l.resolve(p), r)
}

// Rename replaces whatever entry is at the destination, a link included.
func (l *linkFS) Rename(ctx context.Context, from, to string) error {
	from, to = l.parentResolved(from), l.parentResolved(to)
	if target, ok := l.links[from]; ok {
		delete(l.links, from)
		delete(l.files, to)
		l.links[to] = target
		return nil
	}
	delete(l.links, to)
	return l.memFS.Rename(ctx, from, to)
}

func (l *linkFS) Mkdir(ctx context.Context, p string) error {
	return l.memFS.Mkdir(ctx, l.parentResolved(p))
}

func (l *linkFS) Remove(ctx context.Context, p string, isDir bool) error {
	p = l.parentResolved(p)
	if _, ok := l.links[p]; ok {
		delete(l.links, p)
		return nil
	}
	return l.memFS.Remove(ctx, p, isDir)
}
