package dockerengine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/jsonstream"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// countingDaemon serves canned JSON per API path and counts every request, so
// a test can pin how many daemon round trips a handler costs.
type countingDaemon struct {
	mu      sync.Mutex
	counts  map[string]int
	removed []string
	routes  map[string]func(w http.ResponseWriter, r *http.Request)
}

func newCountingDaemon(t *testing.T, routes map[string]any) (*countingDaemon, *Session) {
	t.Helper()
	d := &countingDaemon{counts: map[string]int{}, routes: map[string]func(http.ResponseWriter, *http.Request){}}
	for path, body := range routes {
		switch b := body.(type) {
		case func(http.ResponseWriter, *http.Request):
			d.routes[path] = b
		default:
			d.routes[path] = func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(b) }
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := dockerAPIPath(r.URL.Path)
		key := r.Method + " " + p
		d.mu.Lock()
		d.counts[key]++
		if r.Method == http.MethodDelete {
			d.removed = append(d.removed, p)
		}
		d.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if p == "/_ping" {
			w.Header().Set("Api-Version", "1.54")
			_, _ = w.Write([]byte("OK"))
			return
		}
		if h, ok := d.routes[key]; ok {
			h(w, r)
			return
		}
		if h, ok := d.routes[p]; ok && r.Method == http.MethodGet {
			h(w, r)
			return
		}
		if h, ok := d.routes["DELETE *"]; ok && r.Method == http.MethodDelete {
			h(w, r)
			return
		}
		t.Errorf("unexpected docker request %s", key)
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	raw, err := Connect(context.Background(), plugin.ConnectConfig{
		Transport: plugin.TransportAgent,
		Config:    map[string]any{"endpoint_type": "tcp", "host": host, "port": mustPort(t, port)},
		Net:       directNet{},
	}, "/var/run/docker.sock")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	s, _ := Unwrap(raw)
	return d, s
}

func (d *countingDaemon) count(key string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.counts[key]
}

func (d *countingDaemon) inspects() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for key, c := range d.counts {
		if strings.HasPrefix(key, "GET /containers/") && strings.HasSuffix(key, "/json") && key != "GET /containers/json" {
			n += c
		}
		if strings.HasPrefix(key, "GET /images/") && strings.HasSuffix(key, "/json") && key != "GET /images/json" {
			n += c
		}
	}
	return n
}

func rcFor(s *Session, params map[string]string) *plugin.RequestContext {
	return plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, s, params, url.Values{"limit": {"500"}}, nil)
}

// rcConfirming is a prune request that confirms exactly these previewed ids.
func rcConfirming(s *Session, params map[string]string, ids ...string) *plugin.RequestContext {
	body, _ := json.Marshal(map[string][]string{plugin.PreviewIDsKey: ids})
	return plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, s, params, nil, body)
}

func previewIDs(t *testing.T, res any, err error) []string {
	t.Helper()
	ids := []string{}
	for _, r := range pageItems(t, res, err) {
		ids = append(ids, fmt.Sprint(r["id"]))
	}
	return ids
}

func pageItems(t *testing.T, res any, err error) []Row {
	t.Helper()
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	return res.(plugin.Page[Row]).Items
}

func TestContainerHealthReadsFieldOrStatusText(t *testing.T) {
	cases := []struct {
		summary container.Summary
		want    string
	}{
		{container.Summary{Health: &container.HealthSummary{Status: container.Healthy}}, "healthy"},
		{container.Summary{Health: &container.HealthSummary{Status: container.NoHealthcheck}, Status: "Up 1 minute"}, ""},
		{container.Summary{Status: "Up 3 minutes (unhealthy)"}, "unhealthy"},
		{container.Summary{Status: "Up 3 seconds (health: starting)"}, "starting"},
		{container.Summary{Status: "Up 2 hours (healthy)"}, "healthy"},
		{container.Summary{Status: "Exited (0) 5 minutes ago"}, ""},
	}
	for _, c := range cases {
		if got := containerHealth(c.summary); got != c.want {
			t.Errorf("health(%+v) = %q, want %q", c.summary, got, c.want)
		}
	}
}

func TestPortsFoldIPv4AndIPv6BindingsAndHideWildcardHosts(t *testing.T) {
	got := ports([]container.PortSummary{
		{IP: netip.MustParseAddr("0.0.0.0"), PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
		{IP: netip.MustParseAddr("::"), PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
		{IP: netip.MustParseAddr("127.0.0.1"), PrivatePort: 5432, PublicPort: 15432, Type: "tcp"},
		{PrivatePort: 9000, Type: "udp"},
	})
	if want := "8080->80/tcp, 127.0.0.1:15432->5432/tcp, 9000/udp"; got != want {
		t.Fatalf("ports = %q, want %q", got, want)
	}
}

func TestImageRowsSplitRepositoryFromTags(t *testing.T) {
	cases := []struct {
		tags       []string
		repo, list string
	}{
		{[]string{"alpine:3.20", "alpine:latest"}, "alpine", "3.20, latest"},
		{[]string{"registry.local:5000/team/app:1.2"}, "registry.local:5000/team/app", "1.2"},
		{[]string{"nginx:1.27", "mirror/nginx:1.27"}, "nginx", "1.27, mirror/nginx:1.27"},
		{[]string{"<none>:<none>"}, "", ""},
	}
	for _, c := range cases {
		repo, list := imageRepoTags(c.tags)
		if repo != c.repo || list != c.list {
			t.Errorf("imageRepoTags(%v) = %q,%q want %q,%q", c.tags, repo, list, c.repo, c.list)
		}
	}
	row := imageRow(image.Summary{ID: "sha256:aaaaaaaaaaaaaaaaaaaa"})
	if row["repository"] != "<none>" || row["status"] != "Dangling" {
		t.Fatalf("dangling image row = %+v, want <none> Dangling", row)
	}
}

func TestPullProgressFoldsLayersIntoOnePercent(t *testing.T) {
	p := newPullProgress()
	if p.percent() != nil {
		t.Fatal("percent before any layer size should be unknown")
	}
	p.observe(jsonstream.Message{ID: "l1", Status: "Pulling fs layer"})
	p.observe(jsonstream.Message{ID: "l2", Status: "Pulling fs layer"})
	p.observe(jsonstream.Message{ID: "l1", Status: "Downloading", Progress: &jsonstream.Progress{Current: 50, Total: 100}})
	p.observe(jsonstream.Message{ID: "l2", Status: "Downloading", Progress: &jsonstream.Progress{Current: 0, Total: 300}})
	if got := *p.percent(); got != 12.5 {
		t.Fatalf("percent = %v, want 12.5", got)
	}
	p.observe(jsonstream.Message{ID: "l1", Status: "Pull complete"})
	p.observe(jsonstream.Message{ID: "l2", Status: "Pull complete"})
	if got := *p.percent(); got != 100 {
		t.Fatalf("percent after completion = %v, want 100", got)
	}
	if pullLine(jsonstream.Message{ID: "l1", Status: "Downloading"}) != "" || pullLine(jsonstream.Message{ID: "l1", Status: "Pull complete"}) != "l1: Pull complete" {
		t.Fatal("pull lines should keep milestones and drop per-chunk ticks")
	}
}

type frameRecorder struct {
	ctx    context.Context
	frames []map[string]any
}

func (f *frameRecorder) Read([]byte) (int, error) { <-f.ctx.Done(); return 0, io.EOF }
func (f *frameRecorder) Close() error             { return nil }
func (f *frameRecorder) Context() context.Context { return f.ctx }
func (f *frameRecorder) Write(p []byte) (int, error) {
	var m map[string]any
	if err := json.Unmarshal(p, &m); err != nil {
		return 0, err
	}
	f.frames = append(f.frames, m)
	return len(p), nil
}

func TestPullImageStreamReportsProgressAndOutcome(t *testing.T) {
	pullBody := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fromImage") != "docker.io/library/alpine" || r.URL.Query().Get("tag") != "3.20" {
			t.Errorf("pull query = %s", r.URL.RawQuery)
		}
		enc := json.NewEncoder(w)
		_ = enc.Encode(map[string]any{"status": "Pulling from library/alpine", "id": "3.20"})
		_ = enc.Encode(map[string]any{"status": "Pulling fs layer", "id": "abc"})
		for i := 1; i <= 4; i++ {
			_ = enc.Encode(map[string]any{"status": "Downloading", "id": "abc", "progressDetail": map[string]any{"current": i * 25, "total": 100}})
		}
		_ = enc.Encode(map[string]any{"status": "Pull complete", "id": "abc"})
		_ = enc.Encode(map[string]any{"status": "Digest: sha256:1234"})
	}
	_, s := newCountingDaemon(t, map[string]any{"POST /images/create": pullBody})
	rec := &frameRecorder{ctx: context.Background()}
	if err := PullImageStream(rcFor(s, map[string]string{"image": "alpine:3.20"}), rec); err != nil {
		t.Fatalf("pull stream: %v", err)
	}
	last := rec.frames[len(rec.frames)-1]
	if last["status"] != "done" || last["line"] != "Pulled alpine:3.20" {
		t.Fatalf("last frame = %+v, want done", last)
	}
	var sawHalf, sawLayer bool
	for _, f := range rec.frames {
		if f["percent"] == 50.0 {
			sawHalf = true
		}
		if f["line"] == "abc: Pull complete" {
			sawLayer = true
		}
	}
	if !sawHalf || !sawLayer {
		t.Fatalf("frames %+v lack the 50%% tick or the layer milestone", rec.frames)
	}

	failing := func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errorDetail": map[string]any{"message": "manifest unknown"}, "error": "manifest unknown"})
	}
	_, s2 := newCountingDaemon(t, map[string]any{"POST /images/create": failing})
	rec2 := &frameRecorder{ctx: context.Background()}
	if err := PullImageStream(rcFor(s2, map[string]string{"image": "nope:1"}), rec2); err != nil {
		t.Fatalf("failed pull stream: %v", err)
	}
	if last := rec2.frames[len(rec2.frames)-1]; last["status"] != "failed" || last["error"] != "manifest unknown" {
		t.Fatalf("failed pull last frame = %+v", last)
	}
}

func imageSummary(id string, tags []string, containers int) map[string]any {
	return map[string]any{"Id": id, "RepoTags": tags, "Size": 1000, "Created": 1710000000, "Containers": containers}
}

func summaryContainer(id, name, state, image string, volumes []string, networks map[string]string) map[string]any {
	mounts := []map[string]any{}
	for _, v := range volumes {
		mounts = append(mounts, map[string]any{"Type": "volume", "Name": v})
	}
	nets := map[string]any{}
	for name, netID := range networks {
		nets[name] = map[string]any{"NetworkID": netID}
	}
	return map[string]any{
		"Id": id, "Names": []string{"/" + name}, "Image": image, "ImageID": "sha256:" + image, "State": state,
		"Status": state, "Created": 1710000000, "SizeRw": 4096, "Mounts": mounts,
		"NetworkSettings": map[string]any{"Networks": nets},
	}
}

func TestPrunePreviewsListExactlyWhatThePruneRemoves(t *testing.T) {
	containers := []map[string]any{
		summaryContainer("c1", "web", "running", "used", []string{"data"}, map[string]string{"app": "n-app"}),
		summaryContainer("c2", "job", "exited", "used", nil, map[string]string{"bridge": "n-bridge"}),
	}
	d, s := newCountingDaemon(t, map[string]any{
		"/containers/json": containers,
		"/images/json": []map[string]any{
			imageSummary("sha256:used", []string{"used:1"}, 1),
			imageSummary("sha256:idle", []string{"idle:2"}, 0),
			imageSummary("sha256:dangling", nil, 0),
		},
		"/volumes": map[string]any{"Volumes": []map[string]any{
			{"Name": "data", "Driver": "local"}, {"Name": "orphan", "Driver": "local", "Labels": map[string]string{ComposeProjectLabel: "demo"}},
		}},
		"/system/df": map[string]any{"VolumeUsage": map[string]any{"Items": []map[string]any{
			{"Name": "orphan", "UsageData": map[string]any{"Size": 777, "RefCount": 0}},
		}}},
		"/networks": []map[string]any{
			{"Id": "n-bridge", "Name": "bridge", "Driver": "bridge", "Scope": "local"},
			{"Id": "n-app", "Name": "app", "Driver": "bridge", "Scope": "local"},
			{"Id": "n-idle", "Name": "idle", "Driver": "bridge", "Scope": "local"},
			{"Id": "n-overlay", "Name": "mesh", "Driver": "overlay", "Scope": "swarm"},
		},
		"DELETE /volumes/orphan": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
	})

	names := func(rows []Row) string {
		out := []string{}
		for _, r := range rows {
			out = append(out, fmt.Sprint(r["name"]))
		}
		return strings.Join(out, ",")
	}
	res, err := PrunableContainers(rcFor(s, nil))
	if got := names(pageItems(t, res, err)); got != "job" {
		t.Errorf("prunable containers = %s, want job", got)
	}
	res, err = PrunableImages(rcFor(s, nil))
	if got := names(pageItems(t, res, err)); !strings.HasPrefix(got, "<none> ") || strings.Contains(got, ",") {
		t.Errorf("prunable dangling images = %s, want only the dangling one", got)
	}
	res, err = PrunableImages(rcFor(s, map[string]string{"all": "true"}))
	if got := names(pageItems(t, res, err)); !strings.Contains(got, "idle:2") || strings.Contains(got, "used:1") {
		t.Errorf("prunable unused images = %s, want idle and dangling, not used", got)
	}
	res, err = PrunableVolumes(rcFor(s, nil))
	vols := pageItems(t, res, err)
	if names(vols) != "orphan" || vols[0]["size"] != int64(777) || vols[0]["detail"] != "local · demo" {
		t.Errorf("prunable volumes = %+v, want orphan sized 777", vols)
	}
	if ref, ok := plugin.RefOf(vols[0]); !ok || ref != (plugin.ResourceIdentity{Kind: "volume", Name: "orphan", UID: "orphan"}) {
		t.Errorf("prunable volume ref = %+v (%v), want the volume's identity in the row envelope", ref, ok)
	}
	res, err = PrunableNetworks(rcFor(s, nil))
	if got := names(pageItems(t, res, err)); got != "idle" {
		t.Errorf("prunable networks = %s, want idle", got)
	}
	if d.inspects() != 0 {
		t.Fatalf("prune previews inspected %d objects, want none", d.inspects())
	}

	out, err := PruneVolumes(rcConfirming(s, nil, "orphan"))
	if err != nil {
		t.Fatalf("prune volumes: %v", err)
	}
	if r := out.(PruneResult); len(r.Done) != 1 || r.SpaceReclaimed != 777 {
		t.Fatalf("prune volumes = %+v, want one deleted reclaiming 777", r)
	}
	if strings.Join(d.removed, ",") != "/volumes/orphan" {
		t.Fatalf("removed = %v, want only the orphan volume", d.removed)
	}
}

func TestPruneRemovesOnlyWhatTheUserConfirmed(t *testing.T) {
	var (
		mu         sync.Mutex
		containers = []map[string]any{
			summaryContainer("early", "zz-early", "exited", "img", nil, nil),
			summaryContainer("late", "zz-late", "running", "img", nil, nil),
			summaryContainer("back", "zz-back", "exited", "img", nil, nil),
		}
		volumes = []map[string]any{{"Name": "vol-early", "Driver": "local"}}
	)
	state := func(get func() any) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			_ = json.NewEncoder(w).Encode(get())
		}
	}
	d, s := newCountingDaemon(t, map[string]any{
		"/containers/json": state(func() any { return containers }),
		"/volumes":         state(func() any { return map[string]any{"Volumes": volumes} }),
		"/system/df":       map[string]any{"VolumeUsage": map[string]any{"Items": []any{}}},
		"DELETE *":         func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
	})

	res, err := PrunableContainers(rcFor(s, nil))
	listed := previewIDs(t, res, err)
	if strings.Join(listed, ",") != "early,back" && strings.Join(listed, ",") != "back,early" {
		t.Fatalf("container preview = %v, want early and back", listed)
	}
	mu.Lock()
	containers[1]["State"] = "exited"
	containers[2]["State"] = "running"
	mu.Unlock()
	out, err := PruneContainers(rcConfirming(s, nil, listed...))
	if err != nil {
		t.Fatal(err)
	}
	r := out.(PruneResult)
	if strings.Join(d.removed, ",") != "/containers/early" {
		t.Fatalf("removed = %v; a container stopped during the review must survive", d.removed)
	}
	if len(r.Done) != 1 || len(r.Skipped) != 1 || r.Skipped[0].Name != "zz-back" || r.Skipped[0].Reason != "now running" {
		t.Fatalf("outcome = %+v, want early removed and zz-back skipped as now running", r)
	}

	d.removed = nil
	res, err = PrunableVolumes(rcFor(s, nil))
	listed = previewIDs(t, res, err)
	mu.Lock()
	volumes = append(volumes, map[string]any{"Name": "vol-late", "Driver": "local"})
	mu.Unlock()
	if _, err := PruneVolumes(rcConfirming(s, nil, listed...)); err != nil {
		t.Fatal(err)
	}
	if strings.Join(d.removed, ",") != "/volumes/vol-early" {
		t.Fatalf("removed = %v; a volume created during the review must survive", d.removed)
	}

	out, err = PruneVolumes(rcConfirming(s, nil, "vol-gone"))
	if err != nil {
		t.Fatal(err)
	}
	if r := out.(PruneResult); r.OK || r.Skipped[0].Reason != "no longer exists" {
		t.Fatalf("outcome = %+v, want the vanished volume skipped", r)
	}
	if _, err := PruneVolumes(rcFor(s, nil)); err == nil {
		t.Fatal("a prune without the confirmed ids must be rejected")
	}
}

func TestImagePruneKeepsAnImageTaggedOrUsedSinceThePreview(t *testing.T) {
	images := []map[string]any{imageSummary("sha256:dang", nil, 0), imageSummary("sha256:idle", []string{"idle:1"}, 0)}
	var mu sync.Mutex
	d, s := newCountingDaemon(t, map[string]any{
		"/images/json": func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			_ = json.NewEncoder(w).Encode(images)
		},
		"/containers/json": []map[string]any{},
		"DELETE *":         func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) },
	})
	all := map[string]string{"all": "true"}
	res, err := PrunableImages(rcFor(s, all))
	listed := previewIDs(t, res, err)
	if len(listed) != 2 {
		t.Fatalf("unused image preview = %v, want both", listed)
	}
	mu.Lock()
	images[1]["Containers"] = 1
	mu.Unlock()
	out, err := PruneImages(rcConfirming(s, all, listed...))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(d.removed, ",") != "/images/sha256:dang" {
		t.Fatalf("removed = %v, want only the dangling image", d.removed)
	}
	if r := out.(PruneResult); len(r.Skipped) != 1 || r.Skipped[0].Name != "idle:1" {
		t.Fatalf("outcome = %+v, want idle:1 skipped", r)
	}
}

func TestEngineInfoAndDiskUsageAreCached(t *testing.T) {
	d, s := newCountingDaemon(t, map[string]any{
		"/info":    map[string]any{"Name": "host1", "ServerVersion": "28.5.2", "NCPU": 8, "MemTotal": 16 << 30, "Driver": "overlay2", "OperatingSystem": "Debian", "Swarm": map[string]any{"LocalNodeState": "inactive"}},
		"/version": map[string]any{"Version": "28.5.2", "ApiVersion": "1.51"},
		"/system/df": map[string]any{
			"ImageUsage":  map[string]any{"TotalCount": 10, "ActiveCount": 4, "TotalSize": 1000, "Reclaimable": 250},
			"VolumeUsage": map[string]any{"TotalCount": 3, "ActiveCount": 1, "TotalSize": 0, "Reclaimable": 0},
		},
	})
	for range 3 {
		info, err := EngineInfo(rcFor(s, nil))
		if err != nil {
			t.Fatal(err)
		}
		if row := info.(Row); row["version"] != "28.5.2" || row["apiVersion"] != "1.51" || row["cpus"] != 8 {
			t.Fatalf("engine info = %+v", row)
		}
		res, err := DiskUsage(rcFor(s, nil))
		rows := pageItems(t, res, err)
		if rows[0]["type"] != "Images" || rows[0]["reclaimable"] != int64(250) || rows[0]["reclaimablePct"] != 25.0 {
			t.Fatalf("disk usage images row = %+v", rows[0])
		}
		if rows[2]["reclaimablePct"] != 0.0 {
			t.Fatalf("empty volume usage should not divide by zero: %+v", rows[2])
		}
	}
	if d.count("GET /info") != 1 || d.count("GET /system/df") != 1 {
		t.Fatalf("info called %d times and df %d times, want one each", d.count("GET /info"), d.count("GET /system/df"))
	}
}

// TestLargeInventoryListsWithoutPerItemCalls seeds 250 containers, images and
// volumes and pins every list handler to a constant number of daemon calls.
func TestLargeInventoryListsWithoutPerItemCalls(t *testing.T) {
	const n = 250
	containers := make([]map[string]any, 0, n)
	images := make([]map[string]any, 0, n)
	volumes := make([]map[string]any, 0, n)
	for i := range n {
		containers = append(containers, summaryContainer(fmt.Sprintf("c%03d", i), fmt.Sprintf("app-%03d", i), "running", fmt.Sprintf("img%03d", i), []string{fmt.Sprintf("vol%03d", i)}, nil))
		images = append(images, imageSummary(fmt.Sprintf("sha256:img%03d", i), []string{fmt.Sprintf("app%03d:latest", i)}, 1))
		volumes = append(volumes, map[string]any{"Name": fmt.Sprintf("vol%03d", i), "Driver": "local"})
	}
	d, s := newCountingDaemon(t, map[string]any{
		"/containers/json": containers,
		"/images/json":     images,
		"/volumes":         map[string]any{"Volumes": volumes},
		"/system/df":       map[string]any{"VolumeUsage": map[string]any{"Items": []any{}}},
		"/networks":        []map[string]any{{"Id": "n1", "Name": "bridge"}},
	})
	rc := rcFor(s, nil)
	list := func(h plugin.Handler) []Row {
		res, err := h(rc)
		return pageItems(t, res, err)
	}
	if rows := list(ListContainers); len(rows) != n {
		t.Fatalf("containers = %d, want %d", len(rows), n)
	}
	if rows := list(ListImages); len(rows) != n {
		t.Fatalf("images = %d, want %d", len(rows), n)
	}
	rows := list(ListVolumes)
	if len(rows) != n || rows[0]["usedBy"] != "app-000" {
		t.Fatalf("volumes = %d first=%+v, want %d used by their container", len(rows), rows[0], n)
	}
	list(ListCompose)
	list(ListNetworks)
	if d.inspects() != 0 {
		t.Fatalf("list handlers inspected %d objects, want none", d.inspects())
	}
	var buf bytes.Buffer
	for key, c := range d.counts {
		if c > 3 {
			fmt.Fprintf(&buf, "%s=%d ", key, c)
		}
	}
	if buf.Len() > 0 {
		t.Fatalf("daemon endpoints called more than once per handler: %s", buf.String())
	}
}

func TestLargePrunesListOnceAndRemoveOnlyTheConfirmed(t *testing.T) {
	const n = 250
	containers := make([]map[string]any, 0, n)
	images := make([]map[string]any, 0, n)
	volumes := make([]map[string]any, 0, n)
	networks := []map[string]any{}
	for i := range n {
		containers = append(containers, summaryContainer(fmt.Sprintf("c%03d", i), fmt.Sprintf("job-%03d", i), "exited", "base", nil, nil))
		images = append(images, imageSummary(fmt.Sprintf("sha256:img%03d", i), nil, 0))
		volumes = append(volumes, map[string]any{"Name": fmt.Sprintf("vol%03d", i), "Driver": "local"})
		networks = append(networks, map[string]any{"Id": fmt.Sprintf("n%03d", i), "Name": fmt.Sprintf("net%03d", i), "Scope": "local"})
	}
	d, s := newCountingDaemon(t, map[string]any{
		"/containers/json": containers,
		"/images/json":     images,
		"/volumes":         map[string]any{"Volumes": volumes},
		"/system/df":       map[string]any{"VolumeUsage": map[string]any{"Items": []any{}}},
		"/networks":        networks,
		"DELETE *":         func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) },
	})
	kinds := []struct {
		preview, prune plugin.Handler
		params         map[string]string
	}{
		{PrunableContainers, PruneContainers, nil},
		{PrunableImages, PruneImages, nil},
		{PrunableImages, PruneImages, map[string]string{"all": "true"}},
		{PrunableVolumes, PruneVolumes, nil},
		{PrunableNetworks, PruneNetworks, nil},
	}
	for _, k := range kinds {
		res, err := k.preview(rcFor(s, k.params))
		listed := previewIDs(t, res, err)
		if len(listed) != n {
			t.Fatalf("preview listed %d, want %d", len(listed), n)
		}
		rc := rcConfirming(s, k.params, listed[:10]...)
		out, err := k.prune(rc)
		if err != nil {
			t.Fatal(err)
		}
		if a := rc.AuditDetails(); !strings.HasPrefix(a["requested"], "10: "+listed[0]) || !strings.HasPrefix(a["done"], "10: ") || a["skipped"] != "0" {
			t.Fatalf("prune audit = %v, want the requested ids and per-item outcome", a)
		}
		if r := out.(PruneResult); len(r.Done) != 10 || len(r.Skipped) != 0 {
			t.Fatalf("prune outcome = %d done %d skipped, want 10 and 0", len(r.Done), len(r.Skipped))
		}
	}
	if d.inspects() != 0 {
		t.Fatalf("prunes inspected %d objects, want none", d.inspects())
	}
	if got := len(d.removed); got != 10*len(kinds) {
		t.Fatalf("removed %d objects, want exactly the %d confirmed", got, 10*len(kinds))
	}
	for key, c := range d.counts {
		if strings.HasPrefix(key, "GET ") && c > 2*len(kinds) {
			t.Errorf("%s called %d times: more than one list per handler", key, c)
		}
	}
}

func TestStatsWithoutMemoryLimitDropTheHostTotal(t *testing.T) {
	sample := container.StatsResponse{MemoryStats: container.MemoryStats{Usage: 1 << 20, Limit: 64 << 30}}
	unlimited := statsTracker{unlimited: true}
	f := unlimited.next(sample)
	if _, ok := f["memLimit"]; ok {
		t.Fatalf("unlimited container frame = %+v, want no memLimit", f)
	}
	if _, ok := f["memPct"]; ok || f["memUsed"] == nil {
		t.Fatalf("unlimited container frame = %+v, want memUsed without a percent", f)
	}
	var limited statsTracker
	if f := limited.next(sample); f["memLimit"] != uint64(64<<30) {
		t.Fatalf("limited container frame = %+v, want the limit", f)
	}
}

func TestShortImageRefReadsLikeTheCLI(t *testing.T) {
	for in, want := range map[string]string{
		"docker.io/library/nginx:latest": "nginx:latest",
		"docker.io/grafana/grafana:11":   "grafana/grafana:11",
		"quay.io/podman/hello:latest":    "quay.io/podman/hello:latest",
		"nginx":                          "nginx",
		"alpine:3.20@sha256:beefcafe":    "alpine:3.20",
		"sha256:0123456789abcdef0123":    "0123456789ab",
	} {
		if got := ShortImageRef(in); got != want {
			t.Errorf("ShortImageRef(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrunePreviewPagesOverEqualSizesNeverRepeatAnItem(t *testing.T) {
	const n = 1001
	volumes := make([]map[string]any, 0, n)
	for i := range n {
		volumes = append(volumes, map[string]any{"Name": fmt.Sprintf("empty-%04d", (i*7919)%n), "Driver": "local"})
	}
	_, s := newCountingDaemon(t, map[string]any{
		"/volumes":         map[string]any{"Volumes": volumes},
		"/system/df":       map[string]any{"VolumeUsage": map[string]any{"Items": []any{}}},
		"/containers/json": []any{},
	})
	seen := map[string]bool{}
	cursor := ""
	for range 2 {
		q := url.Values{"limit": {"500"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		res, err := PrunableVolumes(plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, s, nil, q, nil))
		for _, id := range previewIDs(t, res, err) {
			if seen[id] {
				t.Fatalf("%s listed on two pages", id)
			}
			seen[id] = true
		}
		cursor = res.(plugin.Page[Row]).NextCursor
	}
	if len(seen) != 1000 || cursor == "" {
		t.Fatalf("two pages listed %d unique volumes (next %q), want 1000 and more to come", len(seen), cursor)
	}
}

func TestPrunePreviewListsEqualSizesInNaturalNameOrder(t *testing.T) {
	volumes := []map[string]any{}
	for _, n := range []string{"rv-orphan-10", "rv-orphan-2", "rv-orphan-1", "rv-orphan-02"} {
		volumes = append(volumes, map[string]any{"Name": n, "Driver": "local"})
	}
	_, s := newCountingDaemon(t, map[string]any{
		"/volumes":         map[string]any{"Volumes": volumes},
		"/system/df":       map[string]any{"VolumeUsage": map[string]any{"Items": []any{}}},
		"/containers/json": []any{},
	})
	res, err := PrunableVolumes(rcFor(s, nil))
	got := strings.Join(previewIDs(t, res, err), ",")
	if got != "rv-orphan-1,rv-orphan-02,rv-orphan-2,rv-orphan-10" {
		t.Fatalf("preview order = %s, want natural order", got)
	}
}

func TestNaturalCompareReadsDigitRunsAsNumbers(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"bulk-2", "bulk-10", -1},
		{"bulk-100", "bulk-20", 1},
		{"a", "a1", -1},
		{"img7b", "img7a", 1},
		{"x02", "x2", -1},
		{"same", "same", 0},
	} {
		if got := naturalCompare(tc.a, tc.b); got != tc.want {
			t.Fatalf("naturalCompare(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
