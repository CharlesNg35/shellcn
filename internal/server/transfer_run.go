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
	"strings"

	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/internal/export"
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
	// kept lists what a move left in place: folders that still hold entries
	// the move did not take (linked folders, or entries it never listed).
	kept []string
}

// listedEntry is the part of a file browser's listing entry a transfer reads.
// Size is nil when the listing does not say.
type listedEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"isDir"`
	Size    *int64 `json:"size"`
	Symlink string `json:"symlink"`
}

// validName refuses entry names that would leave the target folder or that
// no file system accepts.
func validName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("%w: %q is not a name a file can be copied under", plugin.ErrInvalidInput, name)
	}
	return nil
}

// op runs one route for the transfer as its user, read again each time, so a
// user disabled meanwhile stops the transfer at its next step. done ends the
// route's context; a download's body must be read before it is called.
func (t *transferRun) op(ctx context.Context, end browserEnd, routeID string, params map[string]string, call routeCall) (any, func(), error) {
	user, err := t.s.deps.Store.Users.GetByID(ctx, t.user.ID)
	if err != nil || user.Disabled {
		return nil, func() {}, fmt.Errorf("%w: your account can no longer run this transfer", plugin.ErrForbidden)
	}
	return t.s.callRoute(ctx, user, end.conn.ID, routeID, params, call)
}

func (t *transferRun) do(ctx context.Context, end browserEnd, routeID string, params map[string]string, call routeCall) error {
	_, done, err := t.op(ctx, end, routeID, params, call)
	done()
	return err
}

// list calls fn for every entry of dir. It reads through the same walker as
// exports, so an empty page that still carries a cursor never ends the
// folder early, and a listing that loops or stalls is an error.
func (t *transferRun) list(ctx context.Context, end browserEnd, dir string, fn func(listedEntry) error) error {
	fetch := func(ctx context.Context, cursor string, limit int) (export.ListPage, error) {
		q := url.Values{"limit": {strconv.Itoa(min(limit, plugin.MaxPageLimit))}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		result, done, err := t.op(ctx, end, end.browser.Source.RouteID, end.with(end.pathParam(), dir), routeCall{query: q})
		done()
		if err != nil {
			return export.ListPage{}, err
		}
		raw, err := json.Marshal(result)
		if err != nil {
			return export.ListPage{}, err
		}
		page, err := export.DecodePage(raw)
		if err != nil {
			return export.ListPage{}, fmt.Errorf("%w: the listing of %s is not a file list", plugin.ErrInvalidInput, dir)
		}
		return page, nil
	}
	pager, _ := export.ListPager(fetch)
	_, err := export.Walk(ctx, pager, func(rows []map[string]any) error {
		for _, row := range rows {
			raw, _ := json.Marshal(row)
			var e listedEntry
			if err := json.Unmarshal(raw, &e); err != nil {
				return fmt.Errorf("%w: the listing of %s is not a file list", plugin.ErrInvalidInput, dir)
			}
			if err := validName(e.Name); err != nil {
				return err
			}
			if e.Path == "" {
				e.Path = path.Join(dir, e.Name)
			}
			if err := fn(e); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, export.ErrLoop) || errors.Is(err, export.ErrStalled) {
		return fmt.Errorf("%w: the listing of %s %w", plugin.ErrUnavailable, dir, err)
	}
	return err
}

// names returns the entry names of dir.
func (t *transferRun) names(ctx context.Context, end browserEnd, dir string) (map[string]bool, error) {
	out := map[string]bool{}
	err := t.list(ctx, end, dir, func(e listedEntry) error {
		out[e.Name] = true
		return nil
	})
	return out, err
}

// existingNames returns the items whose name the target folder already holds.
func (t *transferRun) existingNames(ctx context.Context) ([]string, error) {
	taken, err := t.names(ctx, t.dst, t.req.Folder)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, it := range t.req.Items {
		if name := path.Base(it.Path); taken[name] {
			out = append(out, name)
		}
	}
	return out, nil
}

// aliased reports whether the target folder looks like the folder a moved
// item comes from, seen through another connection to the same storage:
// both list exactly the same names. Moving there would copy each file onto
// itself and then delete it. Two distinct folders with the same names are
// refused too, which loses nothing.
func (t *transferRun) aliased(ctx context.Context) (bool, error) {
	target, err := t.names(ctx, t.dst, t.req.Folder)
	if err != nil {
		return false, err
	}
	checked := map[string]bool{}
	for _, it := range t.req.Items {
		parent := path.Dir(it.Path)
		if checked[parent] {
			continue
		}
		checked[parent] = true
		source, err := t.names(ctx, t.src, parent)
		if err != nil {
			return false, err
		}
		if len(source) == len(target) && len(source) > 0 && containsAll(source, target) {
			return true, nil
		}
	}
	return false, nil
}

func containsAll(a, b map[string]bool) bool {
	for k := range b {
		if !a[k] {
			return false
		}
	}
	return true
}

func (t *transferRun) run(ctx context.Context) error {
	for _, it := range t.req.Items {
		e := listedEntry{Name: path.Base(it.Path), Path: it.Path, IsDir: it.IsDir, Size: it.Size}
		if err := t.item(ctx, e, t.req.Folder, 0); err != nil {
			return err
		}
	}
	if len(t.kept) > 0 {
		return fmt.Errorf("%w: moved what it could, but kept %s: it still holds entries that were not moved (linked folders are never copied)", plugin.ErrConflict, strings.Join(t.kept, ", "))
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

func (t *transferRun) moving() bool { return t.req.Mode == "move" }

// removeSource deletes one source entry a move has copied. A folder is
// removed only when empty, so whatever the move did not take stays.
func (t *transferRun) removeSource(ctx context.Context, e listedEntry) error {
	body, _ := json.Marshal(map[string]string{"path": e.Path})
	return t.do(ctx, t.src, t.src.browser.Config.Routes.Delete, t.src.with(t.src.pathParam(), e.Path), routeCall{body: body})
}

func (t *transferRun) folder(ctx context.Context, e listedEntry, folder string, depth int) error {
	// A linked folder could lead back up the tree; it is left out, and a
	// move keeps it (and so its parent) in place.
	if e.Symlink != "" {
		return nil
	}
	body, _ := json.Marshal(map[string]string{"name": e.Name})
	err := t.do(ctx, t.dst, t.dst.browser.Config.Routes.Mkdir, t.dst.with(t.dst.pathParam(), folder), routeCall{body: body})
	merging := errors.Is(err, plugin.ErrConflict) || errors.Is(err, plugin.ErrAlreadyExists)
	if err != nil && (!merging || t.req.Conflict == conflictFail) {
		return err
	}
	t.s.transfers.update(t.id, func(st *transferStatus) { st.Folders++ })
	into := path.Join(folder, e.Name)
	if err := t.list(ctx, t.src, e.Path, func(child listedEntry) error {
		return t.item(ctx, child, into, depth+1)
	}); err != nil {
		return err
	}
	if !t.moving() {
		return nil
	}
	if err := t.removeSource(ctx, e); err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		t.kept = append(t.kept, e.Path)
	}
	return nil
}

func (t *transferRun) file(ctx context.Context, e listedEntry, folder string) error {
	t.s.transfers.update(t.id, func(st *transferStatus) { st.Current = e.Path })
	cfg := t.dst.browser.Config.Upload
	limit := t.s.uploadLimit()
	if cfg.MaxBytes > 0 && cfg.MaxBytes < limit {
		limit = cfg.MaxBytes
	}
	if e.Size != nil && *e.Size > limit {
		return fmt.Errorf("%w: %s is larger than %s accepts in one file", plugin.ErrTooLarge, e.Name, t.dst.conn.Name)
	}
	var counted int64
	open := func() (io.ReadCloser, error) {
		// A retried write reads the file again; its bytes count once.
		t.s.transfers.update(t.id, func(st *transferStatus) { st.Bytes -= counted })
		counted = 0
		result, done, err := t.op(ctx, t.src, t.src.browser.Config.Routes.Download, t.src.with(t.src.pathParam(), e.Path), routeCall{})
		if err != nil {
			done()
			return nil, err
		}
		body, err := downloadBody(result)
		if err != nil {
			done()
			return nil, err
		}
		return &transferReader{body: body, done: done, name: e.Name, limit: limit, want: e.Size, add: func(n int) {
			counted += int64(n)
			t.s.transfers.update(t.id, func(st *transferStatus) { st.Bytes += int64(n) })
		}}, nil
	}

	replacing := t.req.Conflict == conflictOverwrite
	name := e.Name
	if replacing && t.moving() {
		// A move never writes over a file in place: the copy lands under a
		// temporary name first and replaces the old file only once whole.
		name = "." + e.Name + ".shellcn-" + uuid.NewString()[:8] + ".part"
	}
	params := t.dst.with(t.dst.pathParam(), folder)
	switch {
	case replacing && !t.moving():
		params["overwrite"] = "1"
	case t.req.Conflict == conflictKeepBoth:
		params["keep_both"] = "1"
	}
	files := map[string][]plugin.UploadedFile{cfg.FieldName: {plugin.NewStreamedUpload(cfg.FieldName, name, sizeOr(e.Size), open)}}
	if err := t.do(ctx, t.dst, cfg.RouteID, params, routeCall{files: files}); err != nil {
		return err
	}
	if name != e.Name {
		if err := t.replaceWith(ctx, folder, name, e.Name); err != nil {
			return err
		}
	}
	t.s.transfers.update(t.id, func(st *transferStatus) { st.Files++ })
	if t.moving() {
		return t.removeSource(ctx, e)
	}
	return nil
}

// replaceWith renames the whole temporary copy over name, removing the old
// file first if the rename finds it in the way. The source is still intact
// at that point, so a failure loses nothing.
func (t *transferRun) replaceWith(ctx context.Context, folder, temp, name string) error {
	routes := t.dst.browser.Config.Routes
	rename := func() error {
		body, _ := json.Marshal(map[string]string{"name": name})
		return t.do(ctx, t.dst, routes.Rename, t.dst.with(t.dst.pathParam(), path.Join(folder, temp)), routeCall{body: body})
	}
	err := rename()
	if errors.Is(err, plugin.ErrConflict) || errors.Is(err, plugin.ErrAlreadyExists) {
		old := path.Join(folder, name)
		body, _ := json.Marshal(map[string]string{"path": old})
		if err := t.do(ctx, t.dst, routes.Delete, t.dst.with(t.dst.pathParam(), old), routeCall{body: body}); err != nil {
			return fmt.Errorf("could not replace %s: %w", name, err)
		}
		err = rename()
	}
	if err != nil {
		return fmt.Errorf("the new copy of %s is at %s, but could not take its name: %w", name, path.Join(folder, temp), err)
	}
	return nil
}

func sizeOr(size *int64) int64 {
	if size == nil {
		return -1
	}
	return *size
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

// transferReader streams one file from the source: it counts the bytes, stops
// at the upload limit, and fails when the file ends at another size than the
// listing gave, so a short read never counts as a copy. Closing it ends the
// download route's context.
type transferReader struct {
	body  io.ReadCloser
	done  func()
	name  string
	limit int64
	want  *int64
	read  int64
	add   func(int)
}

func (r *transferReader) Read(p []byte) (int, error) {
	n, err := r.body.Read(p)
	r.read += int64(n)
	if n > 0 {
		r.add(n)
	}
	if r.read > r.limit {
		return n, fmt.Errorf("%w: %s is over the %d MiB upload limit", plugin.ErrTooLarge, r.name, r.limit>>20)
	}
	if errors.Is(err, io.EOF) && r.want != nil && r.read != *r.want {
		return n, fmt.Errorf("%w: %s ended after %d of %d bytes", plugin.ErrUnavailable, r.name, r.read, *r.want)
	}
	return n, err
}

func (r *transferReader) Close() error {
	err := r.body.Close()
	r.done()
	return err
}
