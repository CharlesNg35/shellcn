package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// memDisk is one connection's files: a path to its content; a folder holds nil.
type memDisk struct {
	mu    sync.Mutex
	files map[string][]byte
}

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

type memSess struct{ disk *memDisk }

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
				Routes:    plugin.FileBrowserRoutes{Download: "memfs.download", Mkdir: "memfs.mkdir", Delete: "memfs.delete"},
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
		memRoute("memfs.list", plugin.MethodGet, "memfs.read", plugin.RiskSafe, nil, func(_ *plugin.RequestContext, d *memDisk, dir string) (any, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			var items []map[string]any
			for p, c := range d.files {
				if p != "/" && path.Dir(p) == dir {
					items = append(items, map[string]any{"name": path.Base(p), "path": p, "isDir": c == nil, "size": len(c)})
				}
			}
			sort.Slice(items, func(i, j int) bool { return items[i]["path"].(string) < items[j]["path"].(string) })
			return plugin.Page[map[string]any]{Items: items}, nil
		}),
		memRoute("memfs.download", plugin.MethodGet, "memfs.read", plugin.RiskSafe, nil, func(_ *plugin.RequestContext, d *memDisk, p string) (any, error) {
			c, ok := d.get(p)
			if !ok || c == nil {
				return nil, plugin.ErrNotFound
			}
			return &plugin.Download{Name: path.Base(p), Size: int64(len(c)), Body: io.NopCloser(strings.NewReader(string(c)))}, nil
		}),
		memRoute("memfs.upload", plugin.MethodPost, "memfs.write", plugin.RiskWrite, upload, func(rc *plugin.RequestContext, d *memDisk, dir string) (any, error) {
			for _, f := range rc.Uploads("files") {
				target := path.Join(dir, f.Filename)
				if _, exists := d.get(target); exists && rc.Param("overwrite") == "" {
					if rc.Param("keep_both") == "" {
						return nil, fmt.Errorf("%w: %s exists", plugin.ErrConflict, f.Filename)
					}
					target = path.Join(dir, "copy of "+f.Filename)
				}
				src, err := f.Open()
				if err != nil {
					return nil, err
				}
				b, err := io.ReadAll(src)
				_ = src.Close()
				if err != nil {
					return nil, err
				}
				d.put(target, b)
			}
			return map[string]bool{"ok": true}, nil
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
		memRoute("memfs.delete", plugin.MethodDelete, "memfs.write", plugin.RiskDestructive, nil, func(_ *plugin.RequestContext, d *memDisk, p string) (any, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			for k := range d.files {
				if k == p || strings.HasPrefix(k, p+"/") {
					delete(d.files, k)
				}
			}
			return map[string]bool{"ok": true}, nil
		}),
	}
}

func (memFSPlugin) Connect(_ context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	return memSess{disk: diskFor(cfg.ConnectionID)}, nil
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
