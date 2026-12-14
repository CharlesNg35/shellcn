package filesystem

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Bounds for the generic archive walk so a bad selection can't exhaust memory or
// run unbounded.
var (
	archiveMaxEntries = 50000
	archiveMaxBytes   = int64(2) << 30 // 2 GiB
)

type archiveEntry struct {
	path    string
	name    string
	dir     bool
	modTime time.Time
}

// archive plans the whole selection before answering, so limit and permission
// failures surface as a clean error instead of a half-written zip. Symlinked
// directories are stored as empty folders rather than followed, which keeps a
// link loop from recursing forever.
func (h handlers) archive(rc *plugin.RequestContext) (any, error) {
	c, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	var req pathsRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	paths, err := resolvePaths(req.Paths)
	if err != nil {
		return nil, err
	}
	plan := &archivePlan{ctx: rc.Ctx, client: c}
	for _, p := range paths {
		if err := plan.add(p, path.Dir(p)); err != nil {
			return nil, err
		}
	}
	pr, pw := io.Pipe()
	plugin.Go("files archive", func() {
		_ = pw.CloseWithError(plugin.Safely("files archive", func() error { return plan.write(pw) }))
	})
	return &plugin.Download{
		Name: archiveName(paths),
		MIME: "application/zip",
		Size: -1,
		Body: pr,
	}, nil
}

func archiveName(paths []string) string {
	if len(paths) == 1 {
		return path.Base(paths[0]) + ".zip"
	}
	return "archive.zip"
}

type archivePlan struct {
	ctx     context.Context
	client  Client
	entries []archiveEntry
	bytes   int64
}

func (a *archivePlan) add(p, base string) error {
	if err := a.ctx.Err(); err != nil {
		return err
	}
	info, err := lstat(a.ctx, a.client, p)
	if err != nil {
		return mapClientError(a.client, err)
	}
	link := info.Mode()&fs.ModeSymlink != 0
	if link {
		if info, err = a.client.Stat(a.ctx, p); err != nil {
			return nil // dangling link: nothing to archive
		}
	}
	rel := zipName(p, base)
	if rel == "" {
		return nil
	}
	if len(a.entries) >= archiveMaxEntries {
		return fmt.Errorf("%w: the selection has more than %d entries; archive a smaller selection", plugin.ErrTooLarge, archiveMaxEntries)
	}
	a.entries = append(a.entries, archiveEntry{path: p, name: rel, dir: info.IsDir(), modTime: info.ModTime()})
	if !info.IsDir() {
		a.bytes += info.Size()
		if a.bytes > archiveMaxBytes {
			return fmt.Errorf("%w: the selection is larger than %d MiB; archive a smaller selection", plugin.ErrTooLarge, archiveMaxBytes>>20)
		}
		return nil
	}
	if link {
		return nil
	}
	children, err := a.client.ReadDir(a.ctx, p)
	if err != nil {
		return mapClientError(a.client, err)
	}
	for _, child := range children {
		if err := a.add(joinRemote(p, child.Name()), base); err != nil {
			return err
		}
	}
	return nil
}

func (a *archivePlan) write(w io.Writer) error {
	zw := zip.NewWriter(w)
	for _, e := range a.entries {
		if err := a.ctx.Err(); err != nil {
			return err
		}
		if err := a.writeEntry(zw, e); err != nil {
			return fmt.Errorf("archive %s: %w", e.path, err)
		}
	}
	return zw.Close()
}

func (a *archivePlan) writeEntry(zw *zip.Writer, e archiveEntry) error {
	if e.dir {
		_, err := zw.CreateHeader(&zip.FileHeader{Name: e.name + "/", Modified: e.modTime})
		return err
	}
	f, err := a.client.Open(a.ctx, e.path)
	if err != nil {
		return mapClientError(a.client, err)
	}
	defer func() { _ = f.Close() }()
	hw, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Deflate, Modified: e.modTime})
	if err != nil {
		return err
	}
	_, err = io.Copy(hw, f)
	return err
}

func zipName(p, base string) string {
	rel := strings.TrimPrefix(p, strings.TrimSuffix(base, "/")+"/")
	rel = strings.TrimPrefix(rel, "/")
	return strings.TrimPrefix(rel, "./")
}
