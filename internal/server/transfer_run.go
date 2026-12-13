package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strconv"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Bounds for one transfer, so a hostile or looping tree cannot run forever.
var (
	transferMaxDepth   = 64
	transferMaxEntries = 100000
)

type transferRun struct {
	s        *Server
	id       string
	user     models.User
	src, dst browserEnd
	req      transferRequest
	entries  int
}

// listedEntry is the part of a file browser's listing entry a transfer reads.
type listedEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	Symlink string `json:"symlink"`
}

func (t *transferRun) op(ctx context.Context, end browserEnd, routeID string, params map[string]string, query url.Values, body []byte, files map[string][]plugin.UploadedFile) (any, error) {
	return t.s.invokeOp(ctx, t.user.ID, end.conn.ID, routeID, params, query, body, files)
}

// list calls fn for every entry of dir, following the listing's cursor, or its
// offset when it gives only a total.
func (t *transferRun) list(ctx context.Context, end browserEnd, dir string, fn func(listedEntry) error) error {
	cursor, read := "", 0
	for {
		q := url.Values{"limit": {strconv.Itoa(plugin.MaxPageLimit)}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		result, err := t.op(ctx, end, end.browser.Source.RouteID, end.with(end.pathParam(), dir), q, nil, nil)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(result)
		if err != nil {
			return err
		}
		var page struct {
			Items      []listedEntry `json:"items"`
			NextCursor string        `json:"nextCursor"`
			Total      *int          `json:"total"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return fmt.Errorf("%w: the listing of %s is not a file list", plugin.ErrInvalidInput, dir)
		}
		for _, e := range page.Items {
			if err := fn(e); err != nil {
				return err
			}
		}
		read += len(page.Items)
		next := page.NextCursor
		if next == "" && page.Total != nil && read < *page.Total && len(page.Items) > 0 {
			next = strconv.Itoa(read)
		}
		if next == "" || next == cursor || len(page.Items) == 0 {
			return nil
		}
		cursor = next
	}
}

// existingNames returns the items whose name the target folder already holds.
func (t *transferRun) existingNames(ctx context.Context) ([]string, error) {
	wanted := map[string]bool{}
	for _, it := range t.req.Items {
		wanted[path.Base(it.Path)] = true
	}
	var taken []string
	err := t.list(ctx, t.dst, t.req.Folder, func(e listedEntry) error {
		if wanted[e.Name] {
			taken = append(taken, e.Name)
		}
		return nil
	})
	return taken, err
}

func (t *transferRun) run(ctx context.Context) error {
	for _, it := range t.req.Items {
		if err := t.item(ctx, listedEntry{Name: path.Base(it.Path), Path: it.Path, IsDir: it.IsDir, Size: it.Size}, t.req.Folder, 0); err != nil {
			return err
		}
		if t.req.Mode != "move" {
			continue
		}
		if _, err := t.op(ctx, t.src, t.src.browser.Config.Routes.Delete, t.src.with(t.src.pathParam(), it.Path), nil, nil, nil); err != nil {
			return fmt.Errorf("copied %s, but could not remove the original: %w", path.Base(it.Path), err)
		}
	}
	return nil
}

func (t *transferRun) item(ctx context.Context, e listedEntry, folder string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.entries++
	if t.entries > transferMaxEntries || depth > transferMaxDepth {
		return fmt.Errorf("%w: the selection holds more than %d entries or folders deeper than %d", plugin.ErrTooLarge, transferMaxEntries, transferMaxDepth)
	}
	if e.IsDir {
		return t.folder(ctx, e, folder, depth)
	}
	return t.file(ctx, e, folder)
}

func (t *transferRun) folder(ctx context.Context, e listedEntry, folder string, depth int) error {
	// A linked folder could lead back up the tree; it is left out.
	if e.Symlink != "" {
		return nil
	}
	body, _ := json.Marshal(map[string]string{"name": e.Name})
	_, err := t.op(ctx, t.dst, t.dst.browser.Config.Routes.Mkdir, t.dst.with(t.dst.pathParam(), folder), nil, body, nil)
	merging := errors.Is(err, plugin.ErrConflict) || errors.Is(err, plugin.ErrAlreadyExists)
	if err != nil && (!merging || t.req.Conflict == conflictFail) {
		return err
	}
	t.s.transfers.update(t.id, func(st *transferStatus) { st.Folders++ })
	into := path.Join(folder, e.Name)
	return t.list(ctx, t.src, e.Path, func(child listedEntry) error {
		return t.item(ctx, child, into, depth+1)
	})
}

func (t *transferRun) file(ctx context.Context, e listedEntry, folder string) error {
	t.s.transfers.update(t.id, func(st *transferStatus) { st.Current = e.Path })
	var counted int64
	open := func() (io.ReadCloser, error) {
		// A retried write reads the file again; its bytes count once.
		t.s.transfers.update(t.id, func(st *transferStatus) { st.Bytes -= counted })
		counted = 0
		result, err := t.op(ctx, t.src, t.src.browser.Config.Routes.Download, t.src.with(t.src.pathParam(), e.Path), nil, nil, nil)
		if err != nil {
			return nil, err
		}
		body, err := downloadBody(result)
		if err != nil {
			return nil, err
		}
		return &countingReader{ReadCloser: body, add: func(n int) {
			counted += int64(n)
			t.s.transfers.update(t.id, func(st *transferStatus) { st.Bytes += int64(n) })
		}}, nil
	}
	cfg := t.dst.browser.Config.Upload
	if cfg.MaxBytes > 0 && e.Size > cfg.MaxBytes {
		return fmt.Errorf("%w: %s is larger than %s accepts in one file", plugin.ErrTooLarge, e.Name, t.dst.conn.Name)
	}
	params := t.dst.with(t.dst.pathParam(), folder)
	switch t.req.Conflict {
	case conflictOverwrite:
		params["overwrite"] = "1"
	case conflictKeepBoth:
		params["keep_both"] = "1"
	}
	files := map[string][]plugin.UploadedFile{cfg.FieldName: {plugin.NewStreamedUpload(cfg.FieldName, e.Name, e.Size, open)}}
	if _, err := t.op(ctx, t.dst, cfg.RouteID, params, nil, nil, files); err != nil {
		return err
	}
	t.s.transfers.update(t.id, func(st *transferStatus) { st.Files++ })
	return nil
}

func downloadBody(result any) (io.ReadCloser, error) {
	dl, ok := result.(*plugin.Download)
	switch {
	case !ok || dl == nil:
		return nil, fmt.Errorf("%w: the download route did not return a file", plugin.ErrInvalidInput)
	case dl.Body != nil:
		return dl.Body, nil
	case dl.Seeker != nil:
		return dl.Seeker, nil
	case dl.OpenRange != nil && dl.Size >= 0:
		return dl.OpenRange(0, dl.Size)
	default:
		return nil, fmt.Errorf("%w: the download route did not return a file", plugin.ErrInvalidInput)
	}
}

type countingReader struct {
	io.ReadCloser
	add func(int)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if n > 0 {
		c.add(n)
	}
	return n, err
}
