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
	// current is the entry being transferred, as the source and the target
	// name it; a failed call's error names it on the side that failed.
	current entryPaths
	// staged replaces files through a temporary copy renamed over the old
	// one, so the old file goes only once a whole copy exists.
	staged bool
	// kept lists what a move left in place: folders that still hold entries
	// the move did not take, and files whose copy could not be confirmed.
	kept []string
	// distinct records source folders already shown not to be the target
	// folder seen through another connection.
	distinct map[string]bool
	// pending holds, per target folder, moved files waiting for the target's
	// listing to confirm them.
	pending map[string][]pendingMove
	// taken caches, per target folder, the names a move that keeps both
	// knows to be taken.
	taken map[string]map[string]*int64
	// landed caches, when resuming, the file sizes of each target folder.
	landed map[string]map[string]int64
	// seen holds the entry names walked, so a message naming one keeps its case.
	seen map[string]bool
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
	result, done, err := t.s.callRoute(ctx, user, end.conn.ID, routeID, params, call)
	var named *entryError
	if err != nil && t.current.source != "" && ctx.Err() == nil && !errors.As(err, &named) {
		at := t.current.source
		if end.target {
			at = t.current.target
		}
		err = &entryError{path: at, conn: end.conn.Name, err: err}
	}
	return result, done, err
}

type entryPaths struct{ source, target string }

// entryError ties a failed route call to the entry being transferred and
// the connection that refused it, so a failure never reads as a bare status.
type entryError struct {
	path, conn string
	err        error
}

func (e *entryError) Error() string { return e.path + " on " + e.conn + ": " + e.err.Error() }
func (e *entryError) Unwrap() error { return e.err }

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

// knownNames are the file, folder and connection names a message may start with.
func (t *transferRun) knownNames() map[string]bool {
	out := map[string]bool{t.src.conn.Name: true, t.dst.conn.Name: true}
	for _, p := range append([]string{t.req.Folder}, itemPaths(t.req.Items)...) {
		for _, seg := range strings.Split(p, "/") {
			out[seg] = true
		}
	}
	for n := range t.seen {
		out[n] = true
	}
	return out
}

func itemPaths(items []transferItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Path)
	}
	return out
}

func (t *transferRun) run(ctx context.Context) error {
	var err error
	for _, it := range t.req.Items {
		e := listedEntry{Name: path.Base(it.Path), Path: it.Path, IsDir: it.IsDir, Size: it.Size}
		if err = t.item(ctx, e, t.req.Folder, 0); err != nil {
			break
		}
	}
	// Files copied before a failure still have their originals removed once
	// the target confirms them, so a retry has less left to do.
	for folder := range t.pending {
		if ctx.Err() != nil {
			break
		}
		if serr := t.settle(ctx, folder); err == nil {
			err = serr
		}
	}
	if err != nil {
		return err
	}
	if len(t.kept) > 0 {
		return fmt.Errorf("%w: moved what it could, but kept %s: a folder that still holds entries that were not moved (linked folders are never copied) or a file whose copy could not be confirmed whole and under its name stays where it was, next to its copy", plugin.ErrConflict, strings.Join(t.kept, ", "))
	}
	return nil
}

func (t *transferRun) item(ctx context.Context, e listedEntry, folder string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.entries++
	t.current = entryPaths{source: e.Path, target: path.Join(folder, e.Name)}
	if t.seen == nil {
		t.seen = map[string]bool{}
	}
	t.seen[e.Name] = true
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
	if err != nil && (!merging || (t.req.Conflict == conflictFail && !t.req.Resume)) {
		return err
	}
	t.s.transfers.update(t.id, func(st *transferStatus) { st.Folders++ })
	into := path.Join(folder, e.Name)
	here := t.current
	if err := t.list(ctx, t.src, e.Path, func(child listedEntry) error {
		return t.item(ctx, child, into, depth+1)
	}); err != nil {
		return err
	}
	t.current = here
	if err := t.settle(ctx, into); err != nil {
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
	var last *transferReader
	open := func() (io.ReadCloser, error) {
		// A retried write reads the file again; its bytes count once.
		t.s.transfers.update(t.id, func(st *transferStatus) { st.Bytes -= counted })
		counted = 0
		result, done, err := t.op(ctx, t.src, t.src.browser.Config.Routes.Download, t.src.with(t.src.pathParam(), e.Path), routeCall{})
		if err != nil {
			done()
			return nil, err
		}
		body, size, err := downloadBody(result)
		if err != nil {
			done()
			return nil, err
		}
		want := e.Size
		if want == nil && size >= 0 {
			want = &size
		}
		last = &transferReader{body: body, done: done, name: e.Name, limit: limit, want: want, add: func(n int) {
			counted += int64(n)
			t.s.transfers.update(t.id, func(st *transferStatus) { st.Bytes += int64(n) })
		}}
		return last, nil
	}

	if done, err := t.alreadyThere(ctx, e, folder); err != nil || done {
		return err
	}
	var before map[string]*int64
	taken, unlisted := false, false
	if t.moving() && t.req.Conflict == conflictKeepBoth {
		var err error
		before, err = t.namesIn(ctx, folder)
		if _, taken = before[e.Name]; err == nil && taken {
			// The copy will land under a name the target picks, found by
			// what is new since this listing, so it is taken right before
			// the upload and not trusted from the cache.
			if before, err = t.filesIn(ctx, folder); err == nil {
				t.taken[folder] = before
				_, taken = before[e.Name]
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			before, taken, unlisted = nil, false, true
		}
	}
	replacing := t.req.Conflict == conflictOverwrite
	if replacing && !t.staged {
		if err := t.probeSameStorage(ctx, e, folder); err != nil {
			return err
		}
	}
	name := e.Name
	if replacing && t.staged {
		name = e.Name + ".shellcn-" + uuid.NewString()[:8] + ".part"
	}
	params := t.dst.with(t.dst.pathParam(), folder)
	switch {
	case replacing && !t.staged:
		params["overwrite"] = "1"
	case t.req.Conflict == conflictKeepBoth:
		params["keep_both"] = "1"
	}
	files := map[string][]plugin.UploadedFile{cfg.FieldName: {plugin.NewStreamedUpload(cfg.FieldName, name, sizeOr(e.Size), open)}}
	result, done, err := t.op(ctx, t.dst, cfg.RouteID, params, routeCall{files: files})
	done()
	if err != nil {
		return err
	}
	// The route's answer names where the copy landed; the listings below
	// still prove it. Without an answer the name is found by elimination.
	stored := ""
	if answer, ok := plugin.UploadResultOf(result); ok && len(answer.Files) == 1 {
		stored = answer.Files[0].Name
	}
	if err := t.verify(ctx, e, folder, name, last); err != nil {
		if name != e.Name {
			t.removeTarget(ctx, folder, name)
		}
		return err
	}
	if name != e.Name {
		if err := t.replaceWith(ctx, folder, name, e.Name); err != nil {
			return err
		}
	}
	t.s.transfers.update(t.id, func(st *transferStatus) { st.Files++ })
	// Without a listing to prove the copy against, or when the cache said the
	// name was free yet the target reports storing it elsewhere, nothing taken
	// right before the upload can prove that name: the copy stays a copy.
	if unlisted || (!taken && before != nil && stored != "" && stored != e.Name) {
		t.kept = append(t.kept, e.Path)
		return nil
	}
	switch {
	case taken:
		after, err := t.filesIn(ctx, folder)
		if err != nil {
			return err
		}
		t.taken[folder] = after
		if !keptBoth(stored, last.read, before, after) {
			t.kept = append(t.kept, e.Path)
			return nil
		}
		return t.removeSource(ctx, e)
	case t.moving():
		if before != nil {
			read := last.read
			before[e.Name] = &read
		}
		if t.pending == nil {
			t.pending = map[string][]pendingMove{}
		}
		t.pending[folder] = append(t.pending[folder], pendingMove{entry: e, read: last.read})
	}
	return nil
}

// filesIn lists folder's entries on the target with their file sizes; a
// folder is listed with no size.
func (t *transferRun) filesIn(ctx context.Context, folder string) (map[string]*int64, error) {
	out := map[string]*int64{}
	err := t.list(ctx, t.dst, folder, func(entry listedEntry) error {
		if entry.IsDir {
			out[entry.Name] = nil
		} else {
			out[entry.Name] = entry.Size
		}
		return nil
	})
	return out, err
}

// namesIn is what a move that keeps both knows of folder's names: one listing
// the first time, then kept current with the names this transfer itself
// takes, so a file whose name is free costs no listing of its own and is
// confirmed with the rest of the folder in settle. A name it reports taken is
// listed again right before its upload.
func (t *transferRun) namesIn(ctx context.Context, folder string) (map[string]*int64, error) {
	if names, ok := t.taken[folder]; ok {
		return names, nil
	}
	names, err := t.filesIn(ctx, folder)
	if err != nil {
		return nil, err
	}
	if t.taken == nil {
		t.taken = map[string]map[string]*int64{}
	}
	t.taken[folder] = names
	return names, nil
}

// keptBoth confirms a move that kept both under a name other than its own.
// When the upload named where it stored the copy, that name must be new to the
// folder since before the upload and hold the bytes sent; otherwise exactly
// one new name must.
func keptBoth(stored string, read int64, before, after map[string]*int64) bool {
	if stored != "" {
		_, old := before[stored]
		size := after[stored]
		return !old && size != nil && *size == read
	}
	matches := 0
	for n, size := range after {
		if _, old := before[n]; !old && size != nil && *size == read {
			matches++
		}
	}
	return matches == 1
}

// pendingMove is a moved file whose copy streamed whole and waits for the
// target to confirm it before its original goes.
type pendingMove struct {
	entry listedEntry
	read  int64
}

// settle removes the originals of the files moved into folder once the
// target lists each copy at the size that was sent. One listing confirms the
// whole folder, so an upload that read everything but stored less never
// costs the original. (A move that keeps both is confirmed per file instead.)
func (t *transferRun) settle(ctx context.Context, folder string) error {
	moves := t.pending[folder]
	delete(t.pending, folder)
	if len(moves) == 0 {
		return nil
	}
	sizes, err := t.filesIn(ctx, folder)
	if err != nil {
		return err
	}
	for _, m := range moves {
		size := sizes[m.entry.Name]
		switch {
		case size != nil && *size == m.read:
			if err := t.removeSource(ctx, m.entry); err != nil {
				return err
			}
		case size != nil:
			return fmt.Errorf("%w: %s on %s holds %d bytes, but %d were sent; the original was kept", plugin.ErrUnavailable, path.Join(folder, m.entry.Name), t.dst.conn.Name, *size, m.read)
		default:
			t.kept = append(t.kept, m.entry.Path)
		}
	}
	return nil
}

// alreadyThere reports, when resuming, a file an earlier attempt already
// copied: the target holds it at the source's size. A move keeps such a
// source, since this attempt did not see the copy made.
func (t *transferRun) alreadyThere(ctx context.Context, e listedEntry, folder string) (bool, error) {
	if !t.req.Resume || t.req.Conflict != conflictFail || e.Size == nil {
		return false, nil
	}
	sizes, ok := t.landed[folder]
	if !ok {
		sizes = map[string]int64{}
		if err := t.list(ctx, t.dst, folder, func(entry listedEntry) error {
			if !entry.IsDir && entry.Size != nil {
				sizes[entry.Name] = *entry.Size
			}
			return nil
		}); err != nil {
			return false, err
		}
		if t.landed == nil {
			t.landed = map[string]map[string]int64{}
		}
		t.landed[folder] = sizes
	}
	if size, ok := sizes[e.Name]; !ok || size != *e.Size {
		return false, nil
	}
	if t.moving() {
		t.kept = append(t.kept, e.Path)
	}
	return true, nil
}

// verify checks what the upload made of the file before anything relies on
// it: the target read it to its end, at the size the source gave, and is not
// the source folder itself.
func (t *transferRun) verify(ctx context.Context, e listedEntry, folder, name string, r *transferReader) error {
	if err := r.whole(t.dst.conn.Name); err != nil {
		return err
	}
	if name != e.Name {
		return t.notTheSource(ctx, e, folder, name)
	}
	return nil
}

func (t *transferRun) removeTarget(ctx context.Context, folder, name string) {
	p := path.Join(folder, name)
	body, _ := json.Marshal(map[string]string{"path": p})
	_ = t.do(context.WithoutCancel(ctx), t.dst, t.dst.browser.Config.Routes.Delete, t.dst.with(t.dst.pathParam(), p), routeCall{body: body})
}

// probeSameStorage writes an empty probe file into folder and checks it is
// not seen beside e's original, before a copy overwrites in place: on the
// source's own storage, overwriting would truncate the file being read.
func (t *transferRun) probeSameStorage(ctx context.Context, e listedEntry, folder string) error {
	if t.distinct[path.Dir(e.Path)] {
		return nil
	}
	cfg := t.dst.browser.Config.Upload
	probe := "shellcn-probe-" + uuid.NewString()[:8] + ".part"
	empty := func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("")), nil }
	files := map[string][]plugin.UploadedFile{cfg.FieldName: {plugin.NewStreamedUpload(cfg.FieldName, probe, 0, empty)}}
	if err := t.do(ctx, t.dst, cfg.RouteID, t.dst.with(t.dst.pathParam(), folder), routeCall{files: files}); err != nil {
		return err
	}
	defer t.removeTarget(ctx, folder, probe)
	return t.notTheSource(ctx, e, folder, probe)
}

// notTheSource makes sure the target folder is not the source folder seen
// through another connection: the temporary copy just written must not show
// up beside the original. If it does, replacing the old file would delete the
// original, so nothing else is done.
func (t *transferRun) notTheSource(ctx context.Context, e listedEntry, folder, temp string) error {
	parent := path.Dir(e.Path)
	if t.distinct[parent] {
		return nil
	}
	found := false
	if err := t.list(ctx, t.src, parent, func(entry listedEntry) error {
		found = found || entry.Name == temp
		return nil
	}); err != nil {
		return err
	}
	if found {
		return fmt.Errorf("%w: %s on %s is the same storage as %s on %s, so replacing files there would delete the originals; nothing was replaced. Copy to another folder instead", plugin.ErrInvalidInput, folder, t.dst.conn.Name, parent, t.src.conn.Name)
	}
	if t.distinct == nil {
		t.distinct = map[string]bool{}
	}
	t.distinct[parent] = true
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

// downloadBody returns the file's body and its size, or -1 when unknown.
func downloadBody(result any) (io.ReadCloser, int64, error) {
	dl, ok := result.(*plugin.Download)
	if !ok || dl == nil {
		return nil, -1, fmt.Errorf("%w: the download route did not return a file", plugin.ErrInvalidInput)
	}
	size := max(dl.Size, -1)
	switch {
	case dl.Body != nil:
		return dl.Body, size, nil
	case dl.Seeker != nil:
		return dl.Seeker, size, nil
	case dl.OpenRange != nil && dl.Size >= 0:
		body, err := dl.OpenRange(0, dl.Size)
		return body, size, err
	default:
		return nil, -1, fmt.Errorf("%w: the download route did not return a file", plugin.ErrInvalidInput)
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
	eof   bool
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
	if errors.Is(err, io.EOF) {
		r.eof = true
	}
	return n, err
}

// whole reports whether the target read the file to its end. An upload route
// that answered without reading it all has not made a copy, whatever it says.
func (r *transferReader) whole(target string) error {
	if r == nil {
		return fmt.Errorf("%w: %s answered without reading the file", plugin.ErrUnavailable, target)
	}
	if !r.eof {
		return fmt.Errorf("%w: %s read %d bytes of %s and stopped before its end", plugin.ErrUnavailable, target, r.read, r.name)
	}
	return nil
}

func (r *transferReader) Close() error {
	err := r.body.Close()
	r.done()
	return err
}
