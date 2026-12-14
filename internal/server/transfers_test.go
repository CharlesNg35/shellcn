package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/livelease"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// memDisk is one connection's files: a path to its content; a folder holds nil.
// intrusion is a file another writer drops while an upload runs.
type intrusion struct {
	name string
	size int
}

type memDisk struct {
	mu    sync.Mutex
	files map[string][]byte
	// Quirks of a real backend, for the tests that need them.
	emptyFirstPage bool                 // every listing starts with an empty page that carries a cursor
	loopDir        string               // this folder's listing cursor leads back to its first page
	extra          map[string][]any     // extra listing entries per folder (links, odd names)
	shortBy        int                  // downloads end this many bytes early
	unsized        bool                 // neither downloads nor listings give a size
	uploadReads    int                  // uploads read only this many bytes, then answer ok
	uploadIgnores  bool                 // uploads answer ok without opening the file
	storesShort    int                  // uploads keep this many bytes fewer than they read
	hideDotFor     map[string]bool      // these connections list no dotfiles
	listings       map[string]int       // first pages listed, per folder
	intrude        map[string]intrusion // uploading this file also drops another writer's file beside it
	untypedAnswer  bool                 // uploads answer {"ok":true} without naming what they stored
	misreport      map[string]string    // uploading this file stores nothing and answers that it stored the named file
	listingFails   map[string]bool      // listing this folder fails as an unreachable server does
	refusesUploads bool                 // uploads fail as an FTP server refusing a write does
}

// vsftpdRefusal is the reply to a write into a folder it may not write.
const vsftpdRefusal = "Could not create file."

var (
	disksMu sync.Mutex
	disks   = map[string]*memDisk{}
)

func diskFor(connID string) *memDisk {
	disksMu.Lock()
	defer disksMu.Unlock()
	d, ok := disks[connID]
	if !ok {
		d = &memDisk{files: map[string][]byte{"/": nil}}
		disks[connID] = d
	}
	return d
}

func (d *memDisk) put(p string, content []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for dir := path.Dir(p); dir != "/"; dir = path.Dir(dir) {
		d.files[dir] = nil
	}
	d.files[p] = content
}

func (d *memDisk) get(p string) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.files[p]
	return c, ok
}

type memSess struct {
	disk *memDisk
	conn string
}

func (memSess) HealthCheck(context.Context) error { return nil }
func (memSess) OpenChannel(context.Context, plugin.ChannelRequest) (plugin.Channel, error) {
	return nil, plugin.ErrNotSupported
}
func (memSess) Close() error { return nil }

type memFSPlugin struct{}

func (memFSPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "memfs", Version: "0", Title: "MemFS", Category: plugin.CategoryOther,
		Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Tabs: []plugin.Panel{{
			Key: "files", Label: "Files", Type: plugin.PanelFileBrowser,
			Source: &plugin.DataSource{RouteID: "memfs.list", Params: map[string]string{"path": "."}},
			Config: plugin.FileBrowserConfig{
				PathParam: "path",
				Routes:    plugin.FileBrowserRoutes{Download: "memfs.download", Mkdir: "memfs.mkdir", Delete: "memfs.delete", Rename: "memfs.rename"},
				Upload:    plugin.FileUploadConfig{RouteID: "memfs.upload", FieldName: "files", Multiple: true, MaxBytes: plugin.MaxUploadBytes},
				Writable:  true,
			},
		}},
	}
}

func disk(rc *plugin.RequestContext) (*memDisk, error) {
	s, err := plugin.SessionAs[memSess](rc.Session, plugin.ErrUnavailable)
	return s.disk, err
}

func memRoute(id string, method plugin.Method, perm string, risk plugin.RiskLevel, input *plugin.Schema, h func(*plugin.RequestContext, *memDisk, string) (any, error)) plugin.Route {
	return plugin.Route{
		ID: id, Method: method, Path: "/{path}", Permission: perm, Risk: risk, AuditEvent: id, Input: input,
		Handle: func(rc *plugin.RequestContext) (any, error) {
			d, err := disk(rc)
			if err != nil {
				return nil, err
			}
			return h(rc, d, path.Clean("/"+rc.Param("path")))
		},
	}
}

func (memFSPlugin) Routes() []plugin.Route {
	upload := &plugin.Schema{Groups: []plugin.Group{{Name: "Upload", Fields: []plugin.Field{{Key: "files", Label: "Files", Type: plugin.FieldFile, Required: true}}}}}
	name := &plugin.Schema{Groups: []plugin.Group{{Name: "Folder", Fields: []plugin.Field{{Key: "name", Label: "Name", Type: plugin.FieldText, Required: true}}}}}
	return []plugin.Route{
		memRoute("memfs.list", plugin.MethodGet, "memfs.read", plugin.RiskSafe, nil, func(rc *plugin.RequestContext, d *memDisk, dir string) (any, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			sess, _ := plugin.SessionAs[memSess](rc.Session, plugin.ErrUnavailable)
			cursor := rc.Query().Get("cursor")
			if cursor == "" {
				if d.listings == nil {
					d.listings = map[string]int{}
				}
				d.listings[dir]++
			}
			if d.listingFails[dir] {
				return nil, fmt.Errorf("%w: the server did not answer", plugin.ErrUnavailable)
			}
			looping := d.loopDir == dir
			if (d.emptyFirstPage || looping) && cursor == "" {
				return plugin.Page[map[string]any]{Items: []map[string]any{}, NextCursor: "rest"}, nil
			}
			var items []map[string]any
			for p, c := range d.files {
				if p == "/" || path.Dir(p) != dir || (d.hideDotFor[sess.conn] && strings.HasPrefix(path.Base(p), ".")) {
					continue
				}
				item := map[string]any{"name": path.Base(p), "path": p, "isDir": c == nil}
				if !d.unsized {
					item["size"] = len(c)
				}
				items = append(items, item)
			}
			for _, e := range d.extra[dir] {
				items = append(items, e.(map[string]any))
			}
			sort.Slice(items, func(i, j int) bool { return items[i]["path"].(string) < items[j]["path"].(string) })
			next := ""
			if looping {
				next = "rest"
			}
			return plugin.Page[map[string]any]{Items: items, NextCursor: next}, nil
		}),
		memRoute("memfs.download", plugin.MethodGet, "memfs.read", plugin.RiskSafe, nil, func(rc *plugin.RequestContext, d *memDisk, p string) (any, error) {
			c, ok := d.get(p)
			if !ok || c == nil {
				return nil, plugin.ErrNotFound
			}
			if err := rc.Require("memfs.read", plugin.RiskSafe); err != nil {
				return nil, err
			}
			body := c[:max(0, len(c)-d.shortBy)]
			size := int64(len(c))
			if d.unsized {
				size = -1
			}
			return &plugin.Download{Name: path.Base(p), Size: size, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
		}),
		memRoute("memfs.upload", plugin.MethodPost, "memfs.write", plugin.RiskWrite, upload, func(rc *plugin.RequestContext, d *memDisk, dir string) (any, error) {
			if d.refusesUploads {
				return nil, fmt.Errorf("%w: %s", plugin.ErrForbidden, vsftpdRefusal)
			}
			answer := plugin.UploadResult{OK: true}
			for _, f := range rc.Uploads("files") {
				target := path.Join(dir, f.Filename)
				if _, exists := d.get(target); exists && rc.Param("overwrite") == "" {
					if rc.Param("keep_both") == "" {
						return nil, fmt.Errorf("%w: %s exists", plugin.ErrConflict, f.Filename)
					}
					target = path.Join(dir, "copy of "+f.Filename)
					for n := 2; ; n++ {
						if _, taken := d.get(target); !taken {
							break
						}
						target = path.Join(dir, fmt.Sprintf("copy %d of %s", n, f.Filename))
					}
				}
				if as, ok := d.misreport[f.Filename]; ok {
					src, err := f.Open()
					if err != nil {
						return nil, err
					}
					n, _ := io.Copy(io.Discard, src)
					_ = src.Close()
					answer.Files = append(answer.Files, plugin.StoredFile{Name: as, Size: n})
					continue
				}
				if d.uploadIgnores {
					continue
				}
				src, err := f.Open()
				if err != nil {
					return nil, err
				}
				var b []byte
				if d.uploadReads > 0 {
					b = make([]byte, d.uploadReads)
					n, _ := io.ReadFull(src, b)
					b = b[:n]
				} else if b, err = io.ReadAll(src); err != nil {
					_ = src.Close()
					return nil, err
				}
				_ = src.Close()
				d.put(target, b[:max(0, len(b)-d.storesShort)])
				answer.Files = append(answer.Files, plugin.StoredFile{Name: path.Base(target), Size: int64(len(b))})
				if in, ok := d.intrude[f.Filename]; ok {
					d.put(path.Join(path.Dir(target), in.name), bytes.Repeat([]byte("i"), in.size))
				}
			}
			if d.untypedAnswer {
				return map[string]bool{"ok": true}, nil
			}
			return answer, nil
		}),
		memRoute("memfs.mkdir", plugin.MethodPost, "memfs.write", plugin.RiskWrite, name, func(rc *plugin.RequestContext, d *memDisk, dir string) (any, error) {
			var req struct{ Name string }
			if err := rc.Bind(&req); err != nil {
				return nil, err
			}
			p := path.Join(dir, req.Name)
			if _, ok := d.get(p); ok {
				return nil, fmt.Errorf("%w: %s exists", plugin.ErrConflict, req.Name)
			}
			d.put(p, nil)
			return map[string]bool{"ok": true}, nil
		}),
		memRoute("memfs.delete", plugin.MethodDelete, "memfs.write", plugin.RiskDestructive, nil, func(rc *plugin.RequestContext, d *memDisk, p string) (any, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			if len(d.extra[p]) > 0 && rc.Param("recursive") != "1" {
				return nil, fmt.Errorf("%w: %s is not empty", plugin.ErrConflict, path.Base(p))
			}
			for k := range d.files {
				if strings.HasPrefix(k, p+"/") && rc.Param("recursive") != "1" {
					return nil, fmt.Errorf("%w: %s is not empty", plugin.ErrConflict, path.Base(p))
				}
			}
			for k := range d.files {
				if k == p || strings.HasPrefix(k, p+"/") {
					delete(d.files, k)
				}
			}
			return map[string]bool{"ok": true}, nil
		}),
		memRoute("memfs.rename", plugin.MethodPatch, "memfs.write", plugin.RiskWrite, name, func(rc *plugin.RequestContext, d *memDisk, p string) (any, error) {
			var req struct{ Name string }
			if err := rc.Bind(&req); err != nil {
				return nil, err
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			to := path.Join(path.Dir(p), req.Name)
			if _, taken := d.files[to]; taken {
				return nil, fmt.Errorf("%w: %s exists", plugin.ErrConflict, req.Name)
			}
			c, ok := d.files[p]
			if !ok {
				return nil, plugin.ErrNotFound
			}
			delete(d.files, p)
			d.files[to] = c
			return map[string]bool{"ok": true}, nil
		}),
	}
}

func (memFSPlugin) Connect(_ context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	return memSess{disk: diskFor(cfg.ConnectionID), conn: cfg.ConnectionID}, nil
}

func newTransferHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, func(d *server.Deps) { d.Plugins.MustRegister(memFSPlugin{}) })
	ctx := context.Background()
	for _, id := range []string{"m-a", "m-b"} {
		disksMu.Lock()
		delete(disks, id)
		disksMu.Unlock()
		_ = h.store.Connections.Create(ctx, &models.Connection{ID: id, Name: id, Protocol: "memfs", OwnerID: "op", Transport: "direct"})
	}
	return h
}

func transferBody(mode, conflict, folder string, items ...string) string {
	var list []map[string]any
	for _, it := range items {
		dir := strings.HasSuffix(it, "/")
		list = append(list, map[string]any{"path": strings.TrimSuffix(it, "/"), "isDir": dir})
	}
	b, _ := json.Marshal(map[string]any{
		"mode": mode, "conflict": conflict, "folder": folder, "items": list,
		"source": map[string]any{"connectionId": "m-a", "listing": "memfs.list"},
		"target": map[string]any{"connectionId": "m-b", "listing": "memfs.list"},
	})
	return string(b)
}

type transferState struct {
	Final   bool   `json:"final"`
	Done    bool   `json:"done"`
	Outcome string `json:"outcome"`
	Error   string `json:"error"`
	Files   int    `json:"files"`
	Folders int    `json:"folders"`
	Bytes   int64  `json:"bytes"`
}

func runTransfer(t *testing.T, h *harness, user, body string) transferState {
	t.Helper()
	resp := h.do(t, http.MethodPost, "/api/transfers", user, strings.NewReader(body))
	if resp.Status != http.StatusAccepted {
		t.Fatalf("start: %d %s", resp.Status, resp.Body)
	}
	var started struct{ ID string }
	_ = json.Unmarshal(resp.Body, &started)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var st transferState
		_ = json.Unmarshal(h.do(t, http.MethodGet, "/api/transfers/"+started.ID, user, nil).Body, &st)
		if st.Done {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("transfer never finished")
	return transferState{}
}

func TestATransferCopiesFilesAndFoldersToAnotherConnection(t *testing.T) {
	h := newTransferHarness(t)
	a := diskFor("m-a")
	a.put("/docs/readme.txt", []byte("hello"))
	a.put("/docs/deep/notes.md", []byte("notes!"))
	a.put("/photo.jpg", []byte("jpeg-bytes"))
	diskFor("m-b").put("/inbox", nil)

	st := runTransfer(t, h, "op", transferBody("copy", "fail", "/inbox", "/docs/", "/photo.jpg"))
	if st.Outcome != "complete" || st.Files != 3 || st.Folders != 2 || st.Bytes != 21 {
		t.Fatalf("status %+v", st)
	}
	b := diskFor("m-b")
	for p, want := range map[string]string{"/inbox/docs/readme.txt": "hello", "/inbox/docs/deep/notes.md": "notes!", "/inbox/photo.jpg": "jpeg-bytes"} {
		if got, _ := b.get(p); string(got) != want {
			t.Fatalf("%s = %q, want %q", p, got, want)
		}
	}
	if _, ok := a.get("/photo.jpg"); !ok {
		t.Fatal("a copy removed the original")
	}

	rows, _ := h.store.Audit.List(context.Background(), store.AuditFilter{})
	seen := map[string]int{}
	for _, r := range rows {
		seen[r.ConnectionID+" "+r.Event]++
	}
	if seen["m-a memfs.download"] != 3 || seen["m-b memfs.upload"] != 3 || seen["m-b memfs.mkdir"] != 2 ||
		seen["m-a files.transfer"] != 1 || seen["m-b files.transfer"] != 1 {
		t.Fatalf("audit %v", seen)
	}
}

func TestAMoveRemovesTheOriginalOnlyOnceCopied(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-a").put("/a.txt", []byte("A"))
	diskFor("m-b").put("/in", nil)
	st := runTransfer(t, h, "op", transferBody("move", "fail", "/in", "/a.txt"))
	if st.Outcome != "complete" {
		t.Fatalf("status %+v", st)
	}
	if _, ok := diskFor("m-a").get("/a.txt"); ok {
		t.Fatal("the original is still there")
	}
	if got, _ := diskFor("m-b").get("/in/a.txt"); string(got) != "A" {
		t.Fatalf("moved file %q", got)
	}
}

func TestATransferIntoTakenNamesAsksFirst(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-a").put("/a.txt", []byte("new"))
	diskFor("m-b").put("/in/a.txt", []byte("old"))

	resp := h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(transferBody("copy", "fail", "/in", "/a.txt")))
	if resp.Status != http.StatusConflict || !strings.Contains(string(resp.Body), `"conflicts":["a.txt"]`) {
		t.Fatalf("conflict: %d %s", resp.Status, resp.Body)
	}
	runTransfer(t, h, "op", transferBody("copy", "keep_both", "/in", "/a.txt"))
	if got, _ := diskFor("m-b").get("/in/copy of a.txt"); string(got) != "new" {
		t.Fatalf("kept both: %q", got)
	}
	runTransfer(t, h, "op", transferBody("copy", "overwrite", "/in", "/a.txt"))
	if got, _ := diskFor("m-b").get("/in/a.txt"); string(got) != "new" {
		t.Fatalf("replaced: %q", got)
	}
}

func TestATransferNeedsWriteAccessOnTheTarget(t *testing.T) {
	h := newTransferHarness(t)
	ctx := context.Background()
	diskFor("m-a").put("/a.txt", []byte("A"))
	_ = h.store.Grants.Create(ctx, &models.Grant{ID: "g-a", ConnectionID: "m-a", SubjectID: "op2", Access: models.AccessView})
	_ = h.store.Grants.Create(ctx, &models.Grant{ID: "g-b", ConnectionID: "m-b", SubjectID: "op2", Access: models.AccessView})

	resp := h.do(t, http.MethodPost, "/api/transfers", "op2", strings.NewReader(transferBody("copy", "fail", "/", "/a.txt")))
	if resp.Status != http.StatusForbidden {
		t.Fatalf("view-only target: %d %s", resp.Status, resp.Body)
	}
	if _, ok := diskFor("m-b").get("/a.txt"); ok {
		t.Fatal("a file reached a target the user may only view")
	}
}

func TestATransferRefusesABrowserTheManifestDoesNotDeclare(t *testing.T) {
	h := newTransferHarness(t)
	body := strings.Replace(transferBody("copy", "fail", "/", "/a.txt"), `"listing":"memfs.list"}`, `"listing":"memfs.download"}`, 1)
	if resp := h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(body)); resp.Status != http.StatusBadRequest {
		t.Fatalf("undeclared browser: %d %s", resp.Status, resp.Body)
	}
	if resp := h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(transferBody("zap", "fail", "/", "/a.txt"))); resp.Status != http.StatusBadRequest {
		t.Fatalf("bad mode: %d", resp.Status)
	}
}

func TestAnotherUserCannotSeeOrCancelATransfer(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-a").put("/a.txt", []byte("A"))
	resp := h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(transferBody("copy", "fail", "/", "/a.txt")))
	var started struct{ ID string }
	_ = json.Unmarshal(resp.Body, &started)
	if got := h.do(t, http.MethodGet, "/api/transfers/"+started.ID, "op2", nil); got.Status != http.StatusNotFound {
		t.Fatalf("status by another user: %d", got.Status)
	}
	if got := h.do(t, http.MethodDelete, "/api/transfers/"+started.ID, "op2", nil); got.Status != http.StatusNotFound {
		t.Fatalf("cancel by another user: %d", got.Status)
	}
}

func transferBodyTo(mode, conflict, src, dst, folder string, items ...string) string {
	return strings.Replace(strings.Replace(transferBody(mode, conflict, folder, items...),
		`"connectionId":"m-a"`, `"connectionId":"`+src+`"`, 1),
		`"connectionId":"m-b"`, `"connectionId":"`+dst+`"`, 1)
}

func TestAMoveReadsPastAnEmptyFirstPage(t *testing.T) {
	h := newTransferHarness(t)
	a := diskFor("m-a")
	a.put("/docs/one.txt", []byte("1"))
	a.put("/docs/two.txt", []byte("22"))
	a.emptyFirstPage = true
	diskFor("m-b").put("/in", nil)

	st := runTransfer(t, h, "op", transferBody("move", "fail", "/in", "/docs/"))
	if st.Outcome != "complete" || st.Files != 2 {
		t.Fatalf("status %+v", st)
	}
	for p, want := range map[string]string{"/in/docs/one.txt": "1", "/in/docs/two.txt": "22"} {
		if got, _ := diskFor("m-b").get(p); string(got) != want {
			t.Fatalf("%s = %q", p, got)
		}
	}
	if _, ok := a.get("/docs"); ok {
		t.Fatal("the moved folder is still there")
	}
}

func TestAMoveWhoseListingLoopsDeletesNothing(t *testing.T) {
	h := newTransferHarness(t)
	a := diskFor("m-a")
	a.put("/docs/one.txt", []byte("1"))
	a.loopDir = "/docs"
	diskFor("m-b").put("/in", nil)

	st := runTransfer(t, h, "op", transferBody("move", "keep_both", "/in", "/docs/"))
	if st.Outcome != "failed" || !strings.Contains(st.Error, "led back") {
		t.Fatalf("status %+v", st)
	}
	if _, ok := a.get("/docs"); !ok {
		t.Fatal("a move whose listing looped deleted the folder")
	}
}

func TestAMoveRefusesItsOwnFolderOnTheSameConnection(t *testing.T) {
	h := newTransferHarness(t)
	a := diskFor("m-a")
	a.put("/a.txt", []byte("only copy"))
	a.put("/docs/x.txt", []byte("x"))
	for _, body := range []string{
		transferBodyTo("move", "overwrite", "m-a", "m-a", "/", "/a.txt"),
		transferBodyTo("copy", "overwrite", "m-a", "m-a", "/", "/a.txt"),
		transferBodyTo("move", "keep_both", "m-a", "m-a", "/docs/sub", "/docs/"),
		transferBodyTo("move", "keep_both", "m-a", "m-a", "/docs", "/docs/"),
	} {
		if resp := h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(body)); resp.Status != http.StatusBadRequest {
			t.Fatalf("overlap: %d %s", resp.Status, resp.Body)
		}
	}
	if got, _ := a.get("/a.txt"); string(got) != "only copy" {
		t.Fatalf("a.txt = %q", got)
	}
}

// alias makes conn another connection to m-a's storage.
func alias(t *testing.T, h *harness, conn string) *memDisk {
	t.Helper()
	_ = h.store.Connections.Create(context.Background(), &models.Connection{ID: conn, Name: conn, Protocol: "memfs", OwnerID: "op", Transport: "direct"})
	a := diskFor("m-a")
	disksMu.Lock()
	disks[conn] = a
	disksMu.Unlock()
	return a
}

func noPartFiles(t *testing.T, d *memDisk) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	for p := range d.files {
		if strings.HasSuffix(p, ".part") {
			t.Fatalf("a temporary copy was left: %s", p)
		}
	}
}

func TestReplacingOnTheSameStorageThroughAnotherConnectionLosesNothing(t *testing.T) {
	for _, c := range []struct {
		name, mode string
		hideDot    bool
	}{
		{"move, same listing", "move", false},
		{"move, the target hides dotfiles", "move", true},
		{"copy, same listing", "copy", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newTransferHarness(t)
			a := alias(t, h, "m-alias")
			a.put("/share/a.txt", []byte("only copy"))
			a.put("/share/.profile", []byte("p"))
			a.hideDotFor = map[string]bool{"m-alias": c.hideDot}

			st := runTransfer(t, h, "op", transferBodyTo(c.mode, "overwrite", "m-a", "m-alias", "/share", "/share/a.txt"))
			if st.Outcome != "failed" || !strings.Contains(st.Error, "same storage") {
				t.Fatalf("status %+v", st)
			}
			if got, _ := a.get("/share/a.txt"); string(got) != "only copy" {
				t.Fatalf("a.txt = %q", got)
			}
			noPartFiles(t, a)
		})
	}
}

func TestAMoveThatReplacesIntoAnotherFolderWithTheSameNamesGoesAhead(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-a").put("/share/a.txt", []byte("new"))
	diskFor("m-b").put("/in/a.txt", []byte("old"))

	st := runTransfer(t, h, "op", transferBody("move", "overwrite", "/in", "/share/a.txt"))
	if st.Outcome != "complete" {
		t.Fatalf("status %+v", st)
	}
	if got, _ := diskFor("m-b").get("/in/a.txt"); string(got) != "new" {
		t.Fatalf("replaced: %q", got)
	}
}

func TestAnUploadThatDoesNotReadTheWholeFileIsNeverACopy(t *testing.T) {
	for _, c := range []struct {
		name    string
		quirk   func(src, dst *memDisk)
		item    string
		source  string
		wantErr string
	}{
		{"stops early", func(_, dst *memDisk) { dst.uploadReads = 3 }, "/a.txt", "/a.txt", "read 3 bytes of a.txt"},
		{"stops early, no size anywhere", func(src, dst *memDisk) { src.unsized, dst.uploadReads = true, 3 }, "/a.txt", "/a.txt", "read 3 bytes of a.txt"},
		{"stops early inside a folder", func(_, dst *memDisk) { dst.uploadReads = 3 }, "/d/", "/d/a.txt", "read 3 bytes of a.txt"},
		{"never opens it", func(_, dst *memDisk) { dst.uploadIgnores = true }, "/a.txt", "/a.txt", "answered without reading the file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newTransferHarness(t)
			a, b := diskFor("m-a"), diskFor("m-b")
			a.put("/a.txt", []byte("0123456789"))
			a.put("/d/a.txt", []byte("0123456789"))
			c.quirk(a, b)

			st := runTransfer(t, h, "op", transferBody("move", "fail", "/", c.item))
			if st.Outcome != "failed" || !strings.Contains(st.Error, c.wantErr) || st.Files != 0 {
				t.Fatalf("status %+v", st)
			}
			if got, _ := a.get(c.source); string(got) != "0123456789" {
				t.Fatalf("the source: %q", got)
			}
		})
	}
}

func TestAMoveOfAFileWithNoSizeIsConfirmedByTheTarget(t *testing.T) {
	for _, c := range []struct {
		name     string
		quirk    func(dst *memDisk)
		outcome  string
		wantErr  string
		srcStays bool
	}{
		{"the target lists the size that was sent", func(*memDisk) {}, "complete", "", false},
		{"the target holds fewer bytes", func(dst *memDisk) { dst.storesShort = 1 }, "failed", "holds 9 bytes, but 10 were sent", true},
		{"the target lists no size", func(dst *memDisk) { dst.unsized = true }, "failed", "Moved what it could, but kept /a.txt", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newTransferHarness(t)
			a, b := diskFor("m-a"), diskFor("m-b")
			a.put("/a.txt", []byte("0123456789"))
			a.unsized = true
			c.quirk(b)

			st := runTransfer(t, h, "op", transferBody("move", "fail", "/", "/a.txt"))
			if st.Outcome != c.outcome || !strings.Contains(st.Error, c.wantErr) {
				t.Fatalf("status %+v", st)
			}
			if _, ok := a.get("/a.txt"); ok != c.srcStays {
				t.Fatalf("source present = %v", ok)
			}
		})
	}
}

func resumed(body string) string {
	return strings.Replace(body, `"mode":`, `"resume":true,"mode":`, 1)
}

func TestARetryResumesIntoWhatItsFirstAttemptLeft(t *testing.T) {
	h := newTransferHarness(t)
	a, b := diskFor("m-a"), diskFor("m-b")
	a.put("/d/a.txt", []byte("aaa"))
	a.put("/d/b.txt", []byte("bbbb"))
	b.put("/in/d/a.txt", []byte("aaa"))

	if resp := h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(transferBody("copy", "fail", "/in", "/d/"))); resp.Status != http.StatusConflict {
		t.Fatalf("a fresh copy into the leftover: %d %s", resp.Status, resp.Body)
	}
	st := runTransfer(t, h, "op", resumed(transferBody("copy", "fail", "/in", "/d/")))
	if st.Outcome != "complete" || st.Files != 1 {
		t.Fatalf("status %+v", st)
	}
	if got, _ := b.get("/in/d/b.txt"); string(got) != "bbbb" {
		t.Fatalf("b.txt = %q", got)
	}
	if _, ok := b.get("/in/d (2)"); ok {
		t.Fatal("a second copy was started")
	}

	b.put("/in/d/b.txt", []byte("other"))
	st = runTransfer(t, h, "op", resumed(transferBody("copy", "fail", "/in", "/d/")))
	if st.Outcome != "failed" || !strings.Contains(st.Error, "b.txt exists") {
		t.Fatalf("a different file in the way: %+v", st)
	}
	if got, _ := b.get("/in/d/b.txt"); string(got) != "other" {
		t.Fatalf("the different file: %q", got)
	}
}

func TestAFailureARetryWouldMeetAgainIsFinal(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-a").put("/big.bin", []byte("x"))
	body := strings.Replace(transferBody("copy", "fail", "/", "/big.bin"), `"isDir":false`, `"isDir":false,"size":1099511627776`, 1)
	st := runTransfer(t, h, "op", body)
	if st.Outcome != "failed" || !st.Final || !strings.HasPrefix(st.Error, "big.bin is larger") {
		t.Fatalf("too large: %+v", st)
	}

	diskFor("m-a").put("/a.txt", []byte("0123456789"))
	diskFor("m-a").shortBy = 4
	st = runTransfer(t, h, "op", transferBody("copy", "fail", "/", "/a.txt"))
	if st.Outcome != "failed" || st.Final {
		t.Fatalf("a short read may pass on a retry: %+v", st)
	}
}

func TestAJobOnAnUnreachableInstanceIsReportedUntilItsLeaseLapses(t *testing.T) {
	h := newTransferHarness(t)
	gone := livelease.NewInstanceRef("gone", "http://127.0.0.1:1")
	leases := livelease.NewStoreLeaseRegistry(h.store.LiveStateLeases)
	if _, err := leases.Claim(context.Background(), "transfer:job-gone", gone, livelease.ClaimOptions{TTL: 300 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if got := h.do(t, http.MethodGet, "/api/transfers/job-gone", "op", nil); got.Status != http.StatusServiceUnavailable {
		t.Fatalf("while the lease holds: %d %s", got.Status, got.Body)
	}
	time.Sleep(400 * time.Millisecond)
	if got := h.do(t, http.MethodGet, "/api/transfers/job-gone", "op", nil); got.Status != http.StatusNotFound {
		t.Fatalf("after the lease lapsed: %d %s", got.Status, got.Body)
	}
}

func TestAMoveKeepsTheOriginalWhenTheTargetStoredLessThanItRead(t *testing.T) {
	for _, c := range []struct {
		name, conflict, item, source, wantErr string
		taken                                 bool
	}{
		{"a file", "fail", "/a.txt", "/a.txt", "holds 9 bytes, but 10 were sent", false},
		{"a folder", "fail", "/d/", "/d/f.txt", "holds 9 bytes, but 10 were sent", false},
		{"keep both, name free", "keep_both", "/a.txt", "/a.txt", "holds 9 bytes, but 10 were sent", false},
		{"keep both, name taken", "keep_both", "/a.txt", "/a.txt", "Moved what it could, but kept /a.txt", true},
		{"keep both, name taken, no size", "keep_both", "/a.txt", "/a.txt", "Moved what it could, but kept /a.txt", true},
		{"keep both, name taken, untyped answer", "keep_both", "/a.txt", "/a.txt", "Moved what it could, but kept /a.txt", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newTransferHarness(t)
			a, b := diskFor("m-a"), diskFor("m-b")
			a.put("/a.txt", []byte("0123456789"))
			a.put("/d/f.txt", []byte("0123456789"))
			a.unsized = strings.HasSuffix(c.name, "no size")
			b.untypedAnswer = strings.HasSuffix(c.name, "untyped answer")
			b.storesShort = 1
			if c.taken {
				b.put("/in/a.txt", []byte("old"))
			}

			st := runTransfer(t, h, "op", transferBody("move", c.conflict, "/in", c.item))
			if st.Outcome != "failed" || !strings.Contains(st.Error, c.wantErr) {
				t.Fatalf("status %+v", st)
			}
			if got, _ := a.get(c.source); string(got) != "0123456789" {
				t.Fatalf("the original: %q", got)
			}
		})
	}
}

func TestAMoveThatKeepsBothListsTheTargetOnlyForTakenNames(t *testing.T) {
	h := newTransferHarness(t)
	a, b := diskFor("m-a"), diskFor("m-b")
	var items []string
	for i := range 20 {
		p := fmt.Sprintf("/src/f%02d.txt", i)
		a.put(p, []byte("data"))
		items = append(items, p)
	}
	b.put("/in/f00.txt", []byte("old"))
	b.put("/in/f01.txt", []byte("old"))
	for i := range 200 {
		b.put(fmt.Sprintf("/in/other%03d", i), []byte("x"))
	}

	st := runTransfer(t, h, "op", transferBody("move", "keep_both", "/in", items...))
	if st.Outcome != "complete" || st.Files != 20 {
		t.Fatalf("status %+v", st)
	}
	b.mu.Lock()
	got := b.listings["/in"]
	b.mu.Unlock()
	// One listing to learn the names, one right before and one right after
	// each of the 2 taken names, and one to confirm the 18 free names together.
	if got != 6 {
		t.Fatalf("the target folder was listed %d times, want 6", got)
	}
	for _, p := range items {
		if _, ok := a.get(p); ok {
			t.Fatalf("%s stayed", p)
		}
	}
}

func TestAKeepBothMoveOfManyFreeNamesListsABigFolderTwice(t *testing.T) {
	h := newTransferHarness(t)
	a, b := diskFor("m-a"), diskFor("m-b")
	var items []string
	for i := range 500 {
		p := fmt.Sprintf("/src/f%03d.txt", i)
		a.put(p, []byte("data"))
		items = append(items, p)
	}
	for i := range 5000 {
		b.put(fmt.Sprintf("/in/other%04d", i), []byte("x"))
	}

	st := runTransfer(t, h, "op", transferBody("move", "keep_both", "/in", items...))
	if st.Outcome != "complete" || st.Files != 500 {
		t.Fatalf("status %+v", st)
	}
	b.mu.Lock()
	got := b.listings["/in"]
	b.mu.Unlock()
	// One listing to learn the names and one to confirm every copy.
	if got != 2 {
		t.Fatalf("the target folder was listed %d times, want 2", got)
	}
}

func TestAKeepBothMoveIntoATakenNameIgnoresWhatOthersWroteEarlier(t *testing.T) {
	h := newTransferHarness(t)
	a, b := diskFor("m-a"), diskFor("m-b")
	a.put("/in/z.txt", []byte("zzzzzzz"))
	a.put("/in/a.txt", []byte("0123456789"))
	b.put("/out/a.txt", []byte("old"))
	b.storesShort = 5
	// Another writer adds a file the size of a.txt while z.txt uploads,
	// before a.txt's own upload stores it short.
	b.intrude = map[string]intrusion{"z.txt": {"intruder.bin", 10}}
	b.untypedAnswer = true

	runTransfer(t, h, "op", transferBody("move", "keep_both", "/out", "/in/z.txt", "/in/a.txt"))
	if got, _ := a.get("/in/a.txt"); string(got) != "0123456789" {
		t.Fatalf("the original of a short copy is gone: %q", got)
	}
}

func TestAKeepBothMoveConfirmsTheNameTheUploadReports(t *testing.T) {
	t.Run("another writer adds a file of the same size during a short upload", func(t *testing.T) {
		h := newTransferHarness(t)
		a, b := diskFor("m-a"), diskFor("m-b")
		a.put("/in/a.txt", []byte("0123456789"))
		b.put("/out/a.txt", []byte("old"))
		b.storesShort = 5
		b.intrude = map[string]intrusion{"a.txt": {"other.bin", 10}}

		runTransfer(t, h, "op", transferBody("move", "keep_both", "/out", "/in/a.txt"))
		if got, _ := a.get("/in/a.txt"); string(got) != "0123456789" {
			t.Fatalf("the original of a short copy is gone: %q", got)
		}
	})
	t.Run("a free name is taken before the upload reaches it", func(t *testing.T) {
		h := newTransferHarness(t)
		a, b := diskFor("m-a"), diskFor("m-b")
		a.put("/in/z.txt", []byte("zz"))
		a.put("/in/a.txt", []byte("0123456789"))
		b.put("/out", nil)
		b.intrude = map[string]intrusion{"z.txt": {"a.txt", 3}}

		// No listing taken right before this upload can prove the reported
		// name, so the move ends as a copy that keeps its original.
		st := runTransfer(t, h, "op", transferBody("move", "keep_both", "/out", "/in/z.txt", "/in/a.txt"))
		if !strings.Contains(st.Error, "kept /in/a.txt") {
			t.Fatalf("status %+v", st)
		}
		if got, _ := b.get("/out/copy of a.txt"); string(got) != "0123456789" {
			t.Fatalf("copy of a.txt = %q", got)
		}
		if got, _ := a.get("/in/a.txt"); string(got) != "0123456789" {
			t.Fatal("the original went without a proven copy")
		}
		if _, ok := a.get("/in/z.txt"); ok {
			t.Fatal("a confirmed move kept its original")
		}
	})
}

func TestAMisreportedNameNeverConfirmsAnotherWritersFile(t *testing.T) {
	h := newTransferHarness(t)
	a, b := diskFor("m-a"), diskFor("m-b")
	a.put("/in/b.txt", []byte("b"))
	a.put("/in/c.txt", []byte("c"))
	a.put("/in/z.txt", []byte("0123456789"))
	b.put("/out", nil)
	// While the first files upload, another writer takes z.txt and puts a
	// file of z.txt's size under the name the upload then claims it stored.
	b.intrude = map[string]intrusion{"b.txt": {"z.txt", 3}, "c.txt": {"copy of z.txt", 10}}
	b.misreport = map[string]string{"z.txt": "copy of z.txt"}

	runTransfer(t, h, "op", transferBody("move", "keep_both", "/out", "/in/b.txt", "/in/c.txt", "/in/z.txt"))
	if got, _ := a.get("/in/z.txt"); string(got) != "0123456789" {
		t.Fatalf("the original of a copy that was never stored is gone: %q", got)
	}
}

func TestAKeepBothMoveKeepsTheOriginalWhenTheTargetCannotBeListed(t *testing.T) {
	h := newTransferHarness(t)
	a, b := diskFor("m-a"), diskFor("m-b")
	a.put("/in/a.txt", []byte("a"))
	b.put("/out", nil)
	b.listingFails = map[string]bool{"/out": true}

	st := runTransfer(t, h, "op", transferBody("move", "keep_both", "/out", "/in/a.txt"))
	if !strings.Contains(st.Error, "kept /in/a.txt") {
		t.Fatalf("status %+v", st)
	}
	if _, ok := a.get("/in/a.txt"); !ok {
		t.Fatal("a move whose copy could not be confirmed deleted its original")
	}
}

func TestMovesThatKeepBothIntoOneFolderConfirmEachCopy(t *testing.T) {
	for _, c := range []struct {
		name     string
		x, y     string
		existing string
	}{
		{"two items share a name", "aaaa", "0123456789", ""},
		{"same size into a taken name", "aaaa", "bbbb", "old!"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newTransferHarness(t)
			a, b := diskFor("m-a"), diskFor("m-b")
			a.put("/x/a.txt", []byte(c.x))
			a.put("/y/a.txt", []byte(c.y))
			b.put("/in", nil)
			if c.existing != "" {
				b.put("/in/a.txt", []byte(c.existing))
			}

			st := runTransfer(t, h, "op", transferBody("move", "keep_both", "/in", "/x/a.txt", "/y/a.txt"))
			if st.Outcome != "complete" || st.Files != 2 {
				t.Fatalf("status %+v", st)
			}
			for _, p := range []string{"/x/a.txt", "/y/a.txt"} {
				if _, ok := a.get(p); ok {
					t.Fatalf("%s stayed", p)
				}
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			got := map[string]bool{}
			for p, content := range b.files {
				if strings.HasPrefix(p, "/in/") {
					got[string(content)] = true
				}
			}
			for _, want := range []string{c.x, c.y} {
				if !got[want] {
					t.Fatalf("no copy holds %q: %v", want, got)
				}
			}
		})
	}
}

func TestAMoveThatKeepsBothRemovesTheOriginalOnceItsCopyLanded(t *testing.T) {
	h := newTransferHarness(t)
	a, b := diskFor("m-a"), diskFor("m-b")
	a.put("/a.txt", []byte("new contents"))
	b.put("/in/a.txt", []byte("old"))

	st := runTransfer(t, h, "op", transferBody("move", "keep_both", "/in", "/a.txt"))
	if st.Outcome != "complete" {
		t.Fatalf("status %+v", st)
	}
	if _, ok := a.get("/a.txt"); ok {
		t.Fatal("the original stayed")
	}
	if got, _ := b.get("/in/copy of a.txt"); string(got) != "new contents" {
		t.Fatalf("the copy: %q", got)
	}
	if got, _ := b.get("/in/a.txt"); string(got) != "old" {
		t.Fatalf("the kept file: %q", got)
	}
}

func TestAMoveThatReplacesWritesAWholeCopyFirst(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-a").put("/a.txt", []byte("new"))
	b := diskFor("m-b")
	b.put("/in/a.txt", []byte("old"))
	b.put("/in/other.txt", []byte("o"))

	st := runTransfer(t, h, "op", transferBody("move", "overwrite", "/in", "/a.txt"))
	if st.Outcome != "complete" {
		t.Fatalf("status %+v", st)
	}
	if got, _ := b.get("/in/a.txt"); string(got) != "new" {
		t.Fatalf("replaced: %q", got)
	}
	if _, ok := diskFor("m-a").get("/a.txt"); ok {
		t.Fatal("the original is still there")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for p := range b.files {
		if strings.HasSuffix(p, ".part") {
			t.Fatalf("a temporary copy was left: %s", p)
		}
	}
}

func TestAShortReadIsNeverACopy(t *testing.T) {
	h := newTransferHarness(t)
	a := diskFor("m-a")
	a.put("/d/f.txt", []byte("0123456789"))
	a.shortBy = 4
	diskFor("m-b").put("/in", nil)

	st := runTransfer(t, h, "op", transferBody("move", "fail", "/in", "/d/"))
	if st.Outcome != "failed" || !strings.Contains(st.Error, "ended after 6 of 10 bytes") {
		t.Fatalf("status %+v", st)
	}
	if got, _ := a.get("/d/f.txt"); string(got) != "0123456789" {
		t.Fatalf("the source after a short read: %q", got)
	}
}

func TestAMoveKeepsWhatItDidNotTake(t *testing.T) {
	h := newTransferHarness(t)
	a := diskFor("m-a")
	a.put("/d/f.txt", []byte("f"))
	a.extra = map[string][]any{"/d": {map[string]any{"name": "link", "path": "/d/link", "isDir": true, "symlink": "/etc"}}}
	diskFor("m-b").put("/in", nil)

	st := runTransfer(t, h, "op", transferBody("move", "fail", "/in", "/d/"))
	if st.Outcome != "failed" || !strings.HasPrefix(st.Error, "Moved what it could, but kept /d") {
		t.Fatalf("status %+v", st)
	}
	if _, ok := a.get("/d/f.txt"); ok {
		t.Fatal("a moved file stayed")
	}
	if _, ok := a.get("/d"); !ok {
		t.Fatal("the folder holding a linked folder was deleted")
	}
}

func TestATransferRefusesNamesThatLeaveTheFolder(t *testing.T) {
	h := newTransferHarness(t)
	a := diskFor("m-a")
	a.put("/d/f.txt", []byte("f"))
	a.extra = map[string][]any{"/d": {map[string]any{"name": "..", "path": "/d/..", "isDir": false, "size": 1}}}
	diskFor("m-b").put("/in", nil)
	st := runTransfer(t, h, "op", transferBody("move", "fail", "/in", "/d/"))
	if st.Outcome != "failed" || !strings.Contains(st.Error, "is not a name") {
		t.Fatalf("status %+v", st)
	}
	if _, ok := a.get("/d/f.txt"); !ok {
		if _, copied := diskFor("m-b").get("/in/d/f.txt"); !copied {
			t.Fatal("a file was lost")
		}
	}
	if resp := h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(transferBody("copy", "fail", "/in", "/d/.."))); resp.Status != http.StatusBadRequest {
		t.Fatalf("a top-level .. item: %d", resp.Status)
	}
}

// remoteInstance is another gateway instance: it answers health probes and
// records what was forwarded to it.
func remoteInstance(t *testing.T, id string) (livelease.InstanceRef, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			return
		}
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"remote"}`))
	}))
	t.Cleanup(ts.Close)
	return livelease.NewInstanceRef(id, ts.URL), &got
}

func holdSession(t *testing.T, h *harness, connID string, inst livelease.InstanceRef) {
	t.Helper()
	leases := livelease.NewStoreLeaseRegistry(h.store.LiveStateLeases)
	if _, err := leases.Claim(context.Background(), livelease.SessionLeaseKey(connID, "op"), inst, livelease.ClaimOptions{TTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
}

func TestATransferRunsWhereItsSessionsLive(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-a").put("/a.txt", []byte("A"))
	other, forwarded := remoteInstance(t, "other")
	holdSession(t, h, "m-a", other)

	resp := h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(transferBody("copy", "fail", "/", "/a.txt")))
	if resp.Status != http.StatusAccepted || len(*forwarded) != 1 || (*forwarded)[0] != "POST /api/transfers" {
		t.Fatalf("start: %d %s forwarded %v", resp.Status, resp.Body, *forwarded)
	}

	third, _ := remoteInstance(t, "third")
	holdSession(t, h, "m-b", third)
	resp = h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(transferBody("copy", "fail", "/", "/a.txt")))
	if resp.Status != http.StatusServiceUnavailable || !strings.Contains(string(resp.Body), "different gateway instances") {
		t.Fatalf("split ends: %d %s", resp.Status, resp.Body)
	}
}

func TestStatusAndCancelReachTheInstanceRunningTheJob(t *testing.T) {
	h := newTransferHarness(t)
	other, forwarded := remoteInstance(t, "other")
	leases := livelease.NewStoreLeaseRegistry(h.store.LiveStateLeases)
	if _, err := leases.Claim(context.Background(), "transfer:job-elsewhere", other, livelease.ClaimOptions{TTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
	h.do(t, http.MethodGet, "/api/transfers/job-elsewhere", "op", nil)
	h.do(t, http.MethodDelete, "/api/transfers/job-elsewhere", "op", nil)
	if strings.Join(*forwarded, ",") != "GET /api/transfers/job-elsewhere,DELETE /api/transfers/job-elsewhere" {
		t.Fatalf("forwarded %v", *forwarded)
	}
	if got := h.do(t, http.MethodGet, "/api/transfers/nowhere", "op", nil); got.Status != http.StatusNotFound {
		t.Fatalf("unknown job: %d", got.Status)
	}
}

func TestTheTransferLimitHoldsAcrossInstances(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-a").put("/a.txt", []byte("A"))
	leases := livelease.NewStoreLeaseRegistry(h.store.LiveStateLeases)
	other := livelease.NewInstanceRef("other", "http://other.invalid")
	for n := range 2 {
		if _, err := leases.Claim(context.Background(), fmt.Sprintf("transfer-slot:op:%d", n), other, livelease.ClaimOptions{TTL: time.Minute}); err != nil {
			t.Fatal(err)
		}
	}
	resp := h.do(t, http.MethodPost, "/api/transfers", "op", strings.NewReader(transferBody("copy", "fail", "/", "/a.txt")))
	if resp.Status != http.StatusTooManyRequests {
		t.Fatalf("over the limit elsewhere: %d %s", resp.Status, resp.Body)
	}
}

// renamelessFS is memfs without a rename route, so a copy that replaces
// cannot stage and overwrites in place.
type renamelessFS struct{}

func (renamelessFS) Manifest() plugin.Manifest {
	m := memFSPlugin{}.Manifest()
	m.Name, m.Title = "memfsnr", "MemFS without rename"
	p := &m.Tabs[0]
	p.Source.RouteID = "memfsnr.list"
	cfg := p.Config.(plugin.FileBrowserConfig)
	cfg.Routes = plugin.FileBrowserRoutes{Download: "memfsnr.download", Mkdir: "memfsnr.mkdir", Delete: "memfsnr.delete"}
	cfg.Upload.RouteID = "memfsnr.upload"
	p.Config = cfg
	return m
}

func (renamelessFS) Routes() []plugin.Route {
	var out []plugin.Route
	for _, r := range (memFSPlugin{}).Routes() {
		if r.ID == "memfs.rename" {
			continue
		}
		r.ID = strings.Replace(r.ID, "memfs.", "memfsnr.", 1)
		r.AuditEvent = r.ID
		r.Permission = strings.Replace(r.Permission, "memfs.", "memfsnr.", 1)
		out = append(out, r)
	}
	return out
}

func (renamelessFS) Connect(_ context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	return memSess{disk: diskFor(cfg.ConnectionID), conn: cfg.ConnectionID}, nil
}

func TestACopyThatOverwritesInPlaceFirstMakesSureTheTargetIsNotTheSource(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) {
		d.Plugins.MustRegister(memFSPlugin{})
		d.Plugins.MustRegister(renamelessFS{})
	})
	ctx := context.Background()
	for _, id := range []string{"m-a", "m-b", "nr-alias", "nr-other"} {
		disksMu.Lock()
		delete(disks, id)
		disksMu.Unlock()
	}
	_ = h.store.Connections.Create(ctx, &models.Connection{ID: "m-a", Name: "m-a", Protocol: "memfs", OwnerID: "op", Transport: "direct"})
	for _, id := range []string{"nr-alias", "nr-other"} {
		_ = h.store.Connections.Create(ctx, &models.Connection{ID: id, Name: id, Protocol: "memfsnr", OwnerID: "op", Transport: "direct"})
	}
	a := diskFor("m-a")
	disksMu.Lock()
	disks["nr-alias"] = a
	disksMu.Unlock()
	a.put("/share/a.txt", []byte("only copy"))
	diskFor("nr-other").put("/share/a.txt", []byte("old"))

	body := func(dst string) string {
		return strings.Replace(transferBodyTo("copy", "overwrite", "m-a", dst, "/share", "/share/a.txt"), `"listing":"memfs.list"}}`, `"listing":"memfsnr.list"}}`, 1)
	}
	st := runTransfer(t, h, "op", body("nr-alias"))
	if st.Outcome != "failed" || !strings.Contains(st.Error, "same storage") {
		t.Fatalf("same storage: %+v", st)
	}
	if got, _ := a.get("/share/a.txt"); string(got) != "only copy" {
		t.Fatalf("a.txt = %q", got)
	}
	noPartFiles(t, a)

	st = runTransfer(t, h, "op", body("nr-other"))
	if st.Outcome != "complete" {
		t.Fatalf("another storage: %+v", st)
	}
	if got, _ := diskFor("nr-other").get("/share/a.txt"); string(got) != "only copy" {
		t.Fatalf("replaced: %q", got)
	}
	noPartFiles(t, diskFor("nr-other"))
}

func TestAFailedTransferNamesTheFileItCouldNotRead(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-b").put("/out", nil)
	st := runTransfer(t, h, "op", transferBody("copy", "fail", "/out", "/in/gone.txt"))
	if st.Outcome != "failed" || !strings.Contains(st.Error, "/in/gone.txt on m-a: it is not there any more") {
		t.Fatalf("status %+v", st)
	}
}

func TestAFailedTransferNamesTheTargetPathWhenTheTargetRefuses(t *testing.T) {
	h := newTransferHarness(t)
	diskFor("m-a").put("/in/a.txt", []byte("a"))
	b := diskFor("m-b")
	b.put("/out", nil)
	b.refusesUploads = true
	st := runTransfer(t, h, "op", transferBody("copy", "fail", "/out", "/in/a.txt"))
	if st.Outcome != "failed" || st.Error != "/out/a.txt on m-b: permission denied" {
		t.Fatalf("status %+v", st)
	}
}
