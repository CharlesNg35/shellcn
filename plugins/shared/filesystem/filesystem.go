// Package filesystem contains shared manifest and route helpers for file
// browser plugins backed by different remote filesystem protocols.
package filesystem

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// InlineEditLimit caps a text preview; files beyond it are shown truncated and
// can never be saved from the inline editor.
const InlineEditLimit = 1 << 20

type Client interface {
	Home(ctx context.Context) (string, error)
	ReadDir(ctx context.Context, p string) ([]os.FileInfo, error)
	Stat(ctx context.Context, p string) (os.FileInfo, error)
	Open(ctx context.Context, p string) (io.ReadCloser, error)
	Write(ctx context.Context, p string, r io.Reader) error
	Mkdir(ctx context.Context, p string) error
	Rename(ctx context.Context, from, to string) error
	Remove(ctx context.Context, p string, isDir bool) error
}

type ErrorMapper interface {
	MapError(error) error
}

// Seekable is an optional Client capability: a seekable handle enables full HTTP
// Range support for downloads/previews.
type Seekable interface {
	OpenSeeker(ctx context.Context, p string) (io.ReadSeekCloser, error)
}

// RangeOpener is an optional Client capability for backends that read from an
// offset but cannot seek. length <= 0 means to EOF.
type RangeOpener interface {
	OpenRange(ctx context.Context, p string, offset, length int64) (io.ReadCloser, error)
}

// DirPager is an optional Client capability for backends whose listings are
// natively cursor-paged and potentially unbounded (object stores). Implementing
// it makes the browser fetch one bounded page at a time instead of draining a
// directory through ReadDir. The returned cursor is opaque and empty when the
// listing is exhausted; entries are ordered within a page only.
type DirPager interface {
	ReadDirPage(ctx context.Context, p string, cursor string, limit int) ([]os.FileInfo, string, error)
}

// Lstater is an optional Client capability for backends with symlinks: it
// stats a path without following a final symlink.
type Lstater interface {
	Lstat(ctx context.Context, p string) (os.FileInfo, error)
}

// LinkHider is implemented by backends whose server may present a symbolic
// link as an ordinary folder (Samba follows links by default). A recursive
// delete there could empty the linked folder, so only empty folders are
// deleted.
type LinkHider interface {
	MayHideLinks() bool
}

// PathChecker rejects paths the backend would read differently from the
// gateway, such as a backslash an SMB server treats as a separator.
type PathChecker interface {
	CheckPath(p string) error
}

// RootLabeler is an optional Client capability naming the root folder in the
// path bar, such as an object store's bucket.
type RootLabeler interface {
	RootLabel() string
}

// Linker is an optional Client capability that resolves a symlink's target.
type Linker interface {
	ReadLink(ctx context.Context, p string) (string, error)
}

type Session interface {
	Filesystem() (Client, error)
}

type FileEntry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	MIME    string    `json:"mime,omitempty"`
	ModTime time.Time `json:"modTime,omitzero"`
	Mode    string    `json:"mode,omitempty"`
	Symlink string    `json:"symlink,omitempty"`
	Owner   string    `json:"owner,omitempty"`
	Group   string    `json:"group,omitempty"`
}

type FileContent struct {
	Path      string `json:"path"`
	MIME      string `json:"mime,omitempty"`
	Encoding  string `json:"encoding,omitempty"`
	Content   string `json:"content,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// FilePage is one slice of a directory listing. Total is omitted for backends
// paged by DirPager, where the directory size is unknown without draining it;
// Truncated then tells the browser more entries remain behind NextCursor.
type FilePage struct {
	Items      []FileEntry `json:"items"`
	NextCursor string      `json:"nextCursor"`
	Total      *int        `json:"total,omitempty"`
	Path       string      `json:"path"`
	Truncated  bool        `json:"truncated,omitempty"`
	RootLabel  string      `json:"rootLabel,omitempty"`
}

// Spec names a file route set: Prefix and Group form the route IDs
// (prefix.group.op) and paths (/group/op), Protocol scopes permissions and
// audit events, and Resolve opens the backend client for a request (defaults
// to a session implementing Session).
type Spec struct {
	Prefix   string
	Group    string
	Protocol string
	Resolve  func(*plugin.RequestContext) (Client, error)
}

func Routes(prefix, protocol string) []plugin.Route {
	return RoutesFor(Spec{Prefix: prefix, Group: "files", Protocol: protocol})
}

func RoutesFor(spec Spec) []plugin.Route {
	if spec.Group == "" {
		spec.Group = "files"
	}
	h := handlers{resolve: spec.Resolve}
	if h.resolve == nil {
		h.resolve = fsSession
	}
	route := func(op string, method plugin.Method, pathTail, perm string, risk plugin.RiskLevel, input *plugin.Schema, handle plugin.Handler) plugin.Route {
		return plugin.Route{
			ID: spec.Prefix + "." + spec.Group + "." + op, Method: method, Path: "/" + spec.Group + "/" + op + pathTail,
			Permission: spec.Protocol + ".files." + perm, Risk: risk,
			AuditEvent: spec.Protocol + "." + spec.Group + "." + op, Input: input, Handle: handle,
		}
	}
	return []plugin.Route{
		route("list", plugin.MethodGet, "/{path}", "read", plugin.RiskSafe, nil, h.list),
		route("read", plugin.MethodGet, "/{path}", "read", plugin.RiskSafe, nil, h.read),
		route("download", plugin.MethodGet, "/{path}", "read", plugin.RiskSafe, nil, h.download),
		route("stat", plugin.MethodGet, "/{path}", "read", plugin.RiskSafe, nil, h.stat),
		route("write", plugin.MethodPut, "/{path}", "write", plugin.RiskWrite, writeSchema(), h.writeFile),
		route("upload", plugin.MethodPost, "/{path}", "write", plugin.RiskWrite, uploadSchema(), h.upload),
		route("mkdir", plugin.MethodPost, "/{path}", "write", plugin.RiskWrite, nameSchema("Folder"), h.mkdir),
		route("rename", plugin.MethodPatch, "/{path}", "write", plugin.RiskWrite, nameSchema("Name"), h.renameEntry),
		route("delete", plugin.MethodDelete, "/{path}", "write", plugin.RiskDestructive, nil, h.deleteEntry),
		route("move", plugin.MethodPost, "", "write", plugin.RiskWrite, fileOperationSchema("Move"), h.moveEntries),
		route("copy", plugin.MethodPost, "", "write", plugin.RiskWrite, fileOperationSchema("Copy"), h.copyEntries),
		route("chmod", plugin.MethodPost, "", "write", plugin.RiskDestructive, chmodSchema(), h.chmod),
		route("chown", plugin.MethodPost, "", "write", plugin.RiskDestructive, chownSchema(), h.chown),
		route("archive", plugin.MethodPost, "", "read", plugin.RiskSafe, pathsSchema("Archive"), h.archive),
		route("search", plugin.MethodGet, "/{path}", "read", plugin.RiskSafe, nil, h.search),
		route("details", plugin.MethodGet, "/{path}", "read", plugin.RiskSafe, nil, h.details),
	}
}

type handlers struct {
	resolve func(*plugin.RequestContext) (Client, error)
}

func Streams(_ string) []plugin.Stream {
	return nil
}

// FilesOption opts a FilesTab into optional filesystem operations a backend supports.
type FilesOption func(*plugin.FileBrowserConfig)

func WithMove(prefix string) FilesOption {
	return func(c *plugin.FileBrowserConfig) { c.Routes.Move = prefix + ".files.move" }
}

func WithCopy(prefix string) FilesOption {
	return func(c *plugin.FileBrowserConfig) { c.Routes.Copy = prefix + ".files.copy" }
}

func WithChmod(prefix string) FilesOption {
	return func(c *plugin.FileBrowserConfig) { c.Routes.Chmod = prefix + ".files.chmod" }
}

// WithExclusiveCreate marks a backend whose kept upload copies are created
// exclusively (ExclusiveWriter), so two uploads never land on one name.
func WithExclusiveCreate() FilesOption {
	return func(c *plugin.FileBrowserConfig) { c.Upload.KeepBoth = plugin.KeepBothExclusive }
}

func WithArchive(prefix string) FilesOption {
	return func(c *plugin.FileBrowserConfig) { c.Routes.Archive = prefix + ".files.archive" }
}

func FilesTab(prefix string, opts ...FilesOption) plugin.Panel {
	cfg := plugin.FileBrowserConfig{
		PathParam: "path",
		Routes: plugin.FileBrowserRoutes{
			Read:     prefix + ".files.read",
			Download: prefix + ".files.download",
			Write:    prefix + ".files.write",
			Mkdir:    prefix + ".files.mkdir",
			Rename:   prefix + ".files.rename",
			Delete:   prefix + ".files.delete",
			Search:   prefix + ".files.search",
		},
		Upload: plugin.FileUploadConfig{
			RouteID:   prefix + ".files.upload",
			FieldName: "files",
			Multiple:  true,
			MaxBytes:  plugin.MaxUploadBytes,
			KeepBoth:  plugin.KeepBothChecked,
		},
		Writable: true,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	return plugin.Panel{
		Key: "files", Label: "Files", Icon: plugin.Lucide("folder"),
		Type:   plugin.PanelFileBrowser,
		Source: &plugin.DataSource{RouteID: prefix + ".files.list", Params: map[string]string{"path": "."}},
		Config: cfg,
	}
}

func uploadSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Upload", Fields: []plugin.Field{{Key: "files", Label: "Files", Type: plugin.FieldFile, Required: true}}}}}
}

func writeSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Content", Fields: []plugin.Field{{Key: "content", Label: "Content", Type: plugin.FieldTextarea, Required: true}}}}}
}

func nameSchema(label string) *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: label, Fields: []plugin.Field{{
		Key: "name", Label: label, Type: plugin.FieldText, Required: true,
		Placeholder: labelNamePlaceholder(label),
		Validators:  []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^[^/\\]+$`, Message: "Use a single name without slashes."}},
	}}}}}
}

func labelNamePlaceholder(label string) string {
	if label == "Folder" {
		return "new-folder"
	}
	return "new-name.txt"
}

func fsSession(rc *plugin.RequestContext) (Client, error) {
	s, ok := rc.Session.(Session)
	if !ok {
		type sessionGetter interface {
			Session() plugin.Session
		}
		if h, wrapped := rc.Session.(sessionGetter); wrapped {
			s, ok = h.Session().(Session)
		}
	}
	if !ok {
		return nil, fmt.Errorf("%w: filesystem session unavailable", plugin.ErrUnavailable)
	}
	return s.Filesystem()
}

func (h handlers) list(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	p, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	var page FilePage
	if pager, ok := fs.(DirPager); ok {
		page, err = listPage(rc.Ctx, fs, pager, p, req)
	} else {
		var infos []os.FileInfo
		if infos, err = fs.ReadDir(rc.Ctx, p); err == nil {
			page = listWindow(rc.Ctx, fs, p, infos, req)
		}
	}
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	if labeler, ok := fs.(RootLabeler); ok {
		page.RootLabel = labeler.RootLabel()
	}
	return page, nil
}

// listPage asks a cursor-native backend for a single bounded page. Entries are
// sorted within the page only: a global sort would mean draining the directory.
func listPage(ctx context.Context, fs Client, pager DirPager, p string, req plugin.PageRequest) (FilePage, error) {
	infos, next, err := pager.ReadDirPage(ctx, p, req.Cursor, pageLimit(req.Limit))
	if err != nil {
		return FilePage{}, err
	}
	return FilePage{Items: dirEntries(ctx, fs, p, infos), NextCursor: next, Path: p, Truncated: next != ""}, nil
}

// listWindow orders the whole folder, which needs only each link's kind, and
// resolves link targets and owners for the requested page alone.
func listWindow(ctx context.Context, fs Client, dir string, infos []os.FileInfo, req plugin.PageRequest) FilePage {
	ordered := orderInfos(ctx, fs, dir, infos)
	offset, end, next := pageWindow(len(ordered), req)
	total := len(ordered)
	return FilePage{Items: entriesOf(ctx, fs, dir, ordered[offset:end]), NextCursor: next, Total: &total, Path: dir, Truncated: next != ""}
}

func dirEntries(ctx context.Context, fs Client, dir string, infos []os.FileInfo) []FileEntry {
	return entriesOf(ctx, fs, dir, orderInfos(ctx, fs, dir, infos))
}

// listedInfo is an entry and whether it opens as a folder, which for a link
// only a Stat of its target tells.
type listedInfo struct {
	info os.FileInfo
	dir  bool
}

func orderInfos(ctx context.Context, fs Client, dir string, infos []os.FileInfo) []listedInfo {
	listed := make([]listedInfo, len(infos))
	for i, info := range infos {
		listed[i] = listedInfo{info: info, dir: info.IsDir()}
		if isLink(info) {
			// A link to a folder opens like a folder; delete still acts on the link.
			if target, err := fs.Stat(ctx, joinRemote(dir, info.Name())); err == nil && target.IsDir() {
				listed[i].dir = true
			}
		}
	}
	sort.Slice(listed, func(i, j int) bool {
		if listed[i].dir != listed[j].dir {
			return listed[i].dir
		}
		return strings.ToLower(listed[i].info.Name()) < strings.ToLower(listed[j].info.Name())
	})
	return listed
}

func entriesOf(ctx context.Context, fs Client, dir string, listed []listedInfo) []FileEntry {
	linker, _ := fs.(Linker)
	owners, _ := fs.(Chowner)
	var users, groups map[int]string
	if namer, ok := fs.(OwnerNamer); ok && owners != nil && len(listed) > 0 {
		users, groups = namer.OwnerNames(ctx)
	}
	entries := make([]FileEntry, 0, len(listed))
	for _, l := range listed {
		entry := fileEntry(joinRemote(dir, l.info.Name()), l.info)
		entry.IsDir = l.dir
		if owners != nil {
			if uid, gid, ok := owners.Owner(l.info); ok {
				entry.Owner, entry.Group = idLabel(users, uid), idLabel(groups, gid)
			}
		}
		if linker != nil && isLink(l.info) {
			if target, err := linker.ReadLink(ctx, entry.Path); err == nil {
				entry.Symlink = target
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

func pageLimit(limit int) int {
	if limit <= 0 {
		return plugin.DefaultPageLimit
	}
	if limit > plugin.MaxPageLimit {
		return plugin.MaxPageLimit
	}
	return limit
}

func (h handlers) stat(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	p, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	info, err := fs.Stat(rc.Ctx, p)
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	return fileEntry(p, info), nil
}

func (h handlers) read(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	p, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	info, err := fs.Stat(rc.Ctx, p)
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	if info.IsDir() {
		return nil, plugin.ErrInvalidInput
	}
	f, err := fs.Open(rc.Ctx, p)
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	defer func() { _ = f.Close() }()
	buf, err := io.ReadAll(io.LimitReader(f, InlineEditLimit+1))
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	return PreviewContent(p, info.Size(), buf), nil
}

// PreviewContent classifies up to InlineEditLimit+1 leading bytes of a file:
// reading one byte past the limit is what detects truncation, and the cut is
// moved back to a rune boundary so a large text file still previews as text.
func PreviewContent(p string, size int64, head []byte) FileContent {
	truncated := len(head) > InlineEditLimit || size > int64(len(head))
	if len(head) > InlineEditLimit {
		head = TrimPartialRune(head[:InlineEditLimit])
	}
	if size < int64(len(head)) {
		size = int64(len(head))
	}
	mimeType := DetectMIME(p, head)
	content := FileContent{Path: p, MIME: mimeType, Size: size}
	if IsText(mimeType, head) && utf8.Valid(head) {
		content.Encoding = "utf8"
		content.Content = string(head)
		content.Truncated = truncated
		return content
	}
	content.Encoding = "binary"
	return content
}

// TrimPartialRune drops an incomplete UTF-8 sequence left at the end of a
// buffer cut at an arbitrary byte offset.
func TrimPartialRune(b []byte) []byte {
	for i := 0; i < utf8.UTFMax-1 && len(b) > 0; i++ {
		r, size := utf8.DecodeLastRune(b)
		if r != utf8.RuneError || size != 1 {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}

func (h handlers) download(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	p, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	info, err := fs.Stat(rc.Ctx, p)
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	if info.IsDir() {
		return nil, plugin.ErrInvalidInput
	}
	dl := &plugin.Download{
		Name:    path.Base(p),
		MIME:    MimeFor(p),
		Size:    info.Size(),
		ModTime: info.ModTime(),
		Inline:  Flag(rc.Param("inline")),
	}
	switch fsc := fs.(type) {
	case Seekable:
		sk, err := fsc.OpenSeeker(rc.Ctx, p)
		if err != nil {
			return nil, mapClientError(fs, err)
		}
		dl.Seeker = sk
	case RangeOpener:
		dl.OpenRange = func(off, length int64) (io.ReadCloser, error) {
			r, err := fsc.OpenRange(rc.Ctx, p, off, length)
			if err != nil {
				return nil, mapClientError(fs, err)
			}
			return r, nil
		}
	default:
		f, err := fs.Open(rc.Ctx, p)
		if err != nil {
			return nil, mapClientError(fs, err)
		}
		if dl.MIME == "" {
			dl.MIME, f = SniffStream(f)
		}
		dl.Body = f
	}
	return dl, nil
}

func (h handlers) upload(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	dir, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	files := rc.Uploads("files")
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: no files uploaded", plugin.ErrInvalidInput)
	}
	names := make([]string, len(files))
	for i, file := range files {
		if names[i], err = cleanName(file.Filename); err != nil {
			return nil, err
		}
	}
	if Flag(rc.Param("keep_both")) {
		return uploadKeepingBoth(rc.Ctx, fs, dir, files, names)
	}
	existing, err := checkUploadTargets(rc.Ctx, fs, dir, names, Flag(rc.Param("overwrite")))
	if err != nil {
		return nil, err
	}
	stored := make([]plugin.StoredFile, len(files))
	for i, file := range files {
		var size int64
		err := putFile(rc.Ctx, fs, joinRemote(dir, names[i]), existing[i], func(p string, fresh bool) error {
			var err error
			size, err = writeUpload(rc.Ctx, fs, p, file, fresh)
			return err
		})
		if err != nil {
			return nil, partial("uploaded", i, len(files), "", false, mapClientError(fs, err))
		}
		stored[i] = plugin.StoredFile{Name: names[i], Size: size}
	}
	return withKeepBoth(fs, plugin.UploadResult{OK: true, Files: stored}), nil
}

type writeRequest struct {
	Content string `json:"content"`
}

func (h handlers) writeFile(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	p, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	var req writeRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	target, info, err := editTarget(rc.Ctx, fs, p)
	if err != nil {
		return nil, err
	}
	if info != nil && isLink(info) {
		// The backend cannot say where the link points, so the server follows
		// it: the target is edited in place and the link stays.
		if info, err = fs.Stat(rc.Ctx, p); err != nil {
			return nil, mapClientError(fs, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("%w: %s is a folder", plugin.ErrInvalidInput, path.Base(p))
		}
		if err := CheckInlineEditable(info.Size()); err != nil {
			return nil, err
		}
		if err := fs.Write(rc.Ctx, p, strings.NewReader(req.Content)); err != nil {
			return nil, mapClientError(fs, err)
		}
		return map[string]bool{"ok": true}, nil
	}
	if info != nil {
		if info.IsDir() {
			return nil, fmt.Errorf("%w: %s is a folder", plugin.ErrInvalidInput, path.Base(p))
		}
		if err := CheckInlineEditable(info.Size()); err != nil {
			return nil, err
		}
	}
	err = putFile(rc.Ctx, fs, target, info, func(q string, fresh bool) error {
		return writeTo(rc.Ctx, fs, q, strings.NewReader(req.Content), fresh)
	})
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	return map[string]bool{"ok": true}, nil
}

// editTarget follows links from p to the file they name, so saving an edited
// link updates the file it points to and the link itself stays.
func editTarget(ctx context.Context, fs Client, p string) (string, os.FileInfo, error) {
	linker, canRead := fs.(Linker)
	for range 8 {
		info, err := lookup(ctx, fs, p)
		if err != nil || info == nil || !isLink(info) || !canRead {
			return p, info, err
		}
		target, err := linker.ReadLink(ctx, p)
		if err != nil {
			return "", nil, mapClientError(fs, err)
		}
		if !strings.HasPrefix(target, "/") {
			target = path.Join(path.Dir(p), target)
		}
		p = path.Clean(target)
	}
	return "", nil, fmt.Errorf("%w: too many levels of links at %s", plugin.ErrInvalidInput, p)
}

// CheckInlineEditable refuses an inline save over a file the editor could only
// ever have loaded partially: writing it back would truncate the file.
func CheckInlineEditable(size int64) error {
	if size > InlineEditLimit {
		return fmt.Errorf("%w: file is too large to edit inline (over %d MiB); download it, edit it locally and upload it instead", plugin.ErrConflict, InlineEditLimit>>20)
	}
	return nil
}

// checkUploadTargets refuses to replace existing files unless the user agreed,
// and never replaces a folder with a file.
func checkUploadTargets(ctx context.Context, fs Client, dir string, names []string, overwrite bool) ([]os.FileInfo, error) {
	existing := make([]os.FileInfo, len(names))
	var taken []string
	for i, name := range names {
		info, err := lookup(ctx, fs, joinRemote(dir, name))
		if err != nil {
			return nil, err
		}
		if info == nil {
			continue
		}
		if info.IsDir() {
			return nil, fmt.Errorf("%w: a folder named %s already exists in %s", plugin.ErrConflict, name, dir)
		}
		existing[i] = info
		taken = append(taken, name)
	}
	if len(taken) == 0 || overwrite {
		return existing, nil
	}
	if len(taken) == 1 {
		return nil, fmt.Errorf("%w: %s already exists in %s", plugin.ErrConflict, taken[0], dir)
	}
	return nil, fmt.Errorf("%w: %d files already exist in %s: %s", plugin.ErrConflict, len(taken), dir, strings.Join(taken, ", "))
}

// Flag reads a boolean query parameter. Every file route, shared or exec based,
// accepts the same spellings.
func Flag(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true":
		return true
	}
	return false
}

type nameRequest struct {
	Name string `json:"name" validate:"required"`
}

func (h handlers) mkdir(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	dir, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	var req nameRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := cleanName(req.Name)
	if err != nil {
		return nil, err
	}
	target := joinRemote(dir, name)
	if existing, err := lookup(rc.Ctx, fs, target); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, fmt.Errorf("%w: %s already exists in %s", plugin.ErrConflict, name, dir)
	}
	if err := fs.Mkdir(rc.Ctx, target); err != nil {
		return nil, mapClientError(fs, err)
	}
	return map[string]bool{"ok": true}, nil
}

func (h handlers) renameEntry(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	p, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	var req nameRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := cleanName(req.Name)
	if err != nil {
		return nil, err
	}
	target := joinRemote(path.Dir(p), name)
	taken, err := renameTargetTaken(rc.Ctx, fs, p, name)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, fmt.Errorf("%w: %s already exists in %s", plugin.ErrConflict, name, path.Dir(p))
	}
	if err := fs.Rename(rc.Ctx, p, target); err != nil {
		return nil, mapClientError(fs, err)
	}
	return map[string]bool{"ok": true}, nil
}

// renameTargetTaken reports whether another entry already holds name. On a
// case-insensitive share a case-only rename finds the source itself, so those
// look for the exact spelling in the parent listing instead.
func renameTargetTaken(ctx context.Context, fs Client, src, name string) (bool, error) {
	dir, base := path.Dir(src), path.Base(src)
	if name == base {
		return false, nil
	}
	if !strings.EqualFold(name, base) {
		existing, err := lookup(ctx, fs, joinRemote(dir, name))
		return existing != nil, err
	}
	entries, err := fs.ReadDir(ctx, dir)
	if err != nil {
		return false, mapClientError(fs, err)
	}
	for _, entry := range entries {
		if entry.Name() == name {
			return true, nil
		}
	}
	return false, nil
}

func (h handlers) deleteEntry(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	p, err := deleteTarget(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	info, err := lstat(rc.Ctx, fs, p)
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	if !info.IsDir() || isLink(info) {
		if err := fs.Remove(rc.Ctx, p, false); err != nil {
			return nil, mapClientError(fs, err)
		}
		return map[string]bool{"ok": true}, nil
	}
	hider, ok := fs.(LinkHider)
	linksHidden := ok && hider.MayHideLinks()
	if Flag(rc.Param("recursive")) && !linksHidden {
		return map[string]bool{"ok": true}, removeTree(rc.Ctx, fs, p)
	}
	children, err := fs.ReadDir(rc.Ctx, p)
	if err != nil {
		return nil, mapClientError(fs, err)
	}
	if len(children) > 0 && linksHidden {
		return nil, fmt.Errorf("%w: the folder is not empty, and this server may show symbolic links as ordinary folders, so only empty folders are deleted here. Empty it first, or, if the server does not follow links, say so in the connection's settings", plugin.ErrConflict)
	}
	if len(children) > 0 {
		return nil, fmt.Errorf("%w: %s is not empty; confirm a recursive delete to remove it and everything in it", plugin.ErrConflict, path.Base(p))
	}
	if err := fs.Remove(rc.Ctx, p, true); err != nil {
		return nil, mapClientError(fs, err)
	}
	return map[string]bool{"ok": true}, nil
}

// deleteTarget insists on an explicit path and refuses the root, the home folder
// and anything above it, so an empty or shorthand path can never wipe the
// account.
func deleteTarget(ctx context.Context, fs Client, raw string) (string, error) {
	switch strings.TrimSpace(raw) {
	case "", ".", "~", "~/":
		return "", fmt.Errorf("%w: choose a file or folder to delete", plugin.ErrInvalidInput)
	}
	p, err := resolveRemotePath(ctx, fs, raw)
	if err != nil {
		return "", err
	}
	if checker, ok := fs.(PathChecker); ok {
		if err := checker.CheckPath(p); err != nil {
			return "", err
		}
	}
	if p == "/" {
		return "", fmt.Errorf("%w: refusing to delete the root folder", plugin.ErrInvalidInput)
	}
	home, err := homePath(ctx, fs)
	if err != nil {
		return "", err
	}
	if p == home || strings.HasPrefix(home, p+"/") {
		return "", fmt.Errorf("%w: refusing to delete %s, which holds the home folder", plugin.ErrInvalidInput, p)
	}
	return p, nil
}

func lstat(ctx context.Context, fs Client, p string) (os.FileInfo, error) {
	if l, ok := fs.(Lstater); ok {
		return l.Lstat(ctx, p)
	}
	return fs.Stat(ctx, p)
}

func resolveRemotePath(ctx context.Context, fs Client, raw string) (string, error) {
	if strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("%w: invalid path", plugin.ErrInvalidInput)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "." || raw == "~" {
		return homePath(ctx, fs)
	}
	if strings.HasPrefix(raw, "~/") {
		home, err := homePath(ctx, fs)
		if err != nil {
			return "", err
		}
		raw = joinRemote(home, strings.TrimPrefix(raw, "~/"))
	}
	return cleanRemotePath(raw)
}

func homePath(ctx context.Context, fs Client) (string, error) {
	home, err := fs.Home(ctx)
	if err != nil {
		return "", mapClientError(fs, err)
	}
	return cleanRemotePath(home)
}

func cleanRemotePath(raw string) (string, error) {
	if strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("%w: invalid path", plugin.ErrInvalidInput)
	}
	if strings.TrimSpace(raw) == "" {
		raw = "/"
	}
	clean := path.Clean("/" + strings.TrimPrefix(raw, "/"))
	if clean == "." {
		clean = "/"
	}
	return clean, nil
}

func cleanName(raw string) (string, error) {
	name := path.Base(strings.TrimSpace(raw))
	if name == "." || name == "/" || name == "" || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("%w: invalid name", plugin.ErrInvalidInput)
	}
	return name, nil
}

func joinRemote(dir, name string) string {
	if dir == "/" {
		return "/" + name
	}
	return path.Join(dir, name)
}

func fileEntry(p string, info os.FileInfo) FileEntry {
	return FileEntry{
		Name:    info.Name(),
		Path:    p,
		IsDir:   info.IsDir(),
		Size:    info.Size(),
		MIME:    MimeFor(p),
		ModTime: info.ModTime(),
		Mode:    info.Mode().String(),
	}
}

func pageWindow(total int, req plugin.PageRequest) (offset, end int, next string) {
	offset = cursorOffset(req.Cursor)
	if offset < 0 || offset > total {
		offset = 0
	}
	end = min(offset+pageLimit(req.Limit), total)
	if end < total {
		next = base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(end)))
	}
	return offset, end, next
}

func cursorOffset(cursor string) int {
	if cursor == "" {
		return 0
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil {
		return 0
	}
	return n
}

// MimeFor returns the MIME type for a path by file extension, or "" if unknown.
func MimeFor(p string) string {
	return mime.TypeByExtension(strings.ToLower(path.Ext(p)))
}

// DetectMIME resolves a preview MIME, preferring the extension type and sniffing
// leading bytes when it's unknown. Never returns "" (unknown → octet-stream).
func DetectMIME(p string, buf []byte) string {
	if m := MimeFor(p); m != "" && m != "application/octet-stream" {
		return m
	}
	return http.DetectContentType(buf)
}

// SniffStream is the streaming counterpart to DetectMIME: it peeks a stream's
// leading bytes for the MIME and returns a reader that replays them so the body
// streams whole. Never returns "".
func SniffStream(r io.ReadCloser) (string, io.ReadCloser) {
	head := make([]byte, 512)
	n, _ := io.ReadFull(r, head)
	head = head[:n]
	return http.DetectContentType(head), &prefixReadCloser{Reader: io.MultiReader(bytes.NewReader(head), r), closer: r}
}

type prefixReadCloser struct {
	io.Reader
	closer io.Closer
}

func (p *prefixReadCloser) Close() error { return p.closer.Close() }

// IsText reports whether a preview buffer should be served as editable text.
func IsText(mimeType string, buf []byte) bool {
	return strings.HasPrefix(mimeType, "text/") ||
		strings.Contains(mimeType, "json") ||
		strings.Contains(mimeType, "xml") ||
		strings.Contains(mimeType, "yaml") ||
		utf8.Valid(buf)
}

func mapClientError(fs Client, err error) error {
	if err == nil {
		return nil
	}
	if mapper, ok := fs.(ErrorMapper); ok {
		if mapped := mapper.MapError(err); mapped != nil {
			return mapped
		}
	}
	if !errors.Is(err, plugin.ErrTooLarge) && isNoSpace(err) {
		return NoSpace()
	}
	for _, known := range []error{plugin.ErrNotFound, plugin.ErrForbidden, plugin.ErrInvalidInput, plugin.ErrConflict, plugin.ErrTooLarge, plugin.ErrUnavailable, plugin.ErrNotSupported} {
		if errors.Is(err, known) {
			return err
		}
	}
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %w", plugin.ErrConflict, err)
	}
	if os.IsNotExist(err) {
		return plugin.ErrNotFound
	}
	if os.IsPermission(err) {
		return plugin.ErrForbidden
	}
	return fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)
}
