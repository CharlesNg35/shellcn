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
	res, err = PrunableNetworks(rcFor(s, nil))
	if got := names(pageItems(t, res, err)); got != "idle" {
		t.Errorf("prunable networks = %s, want idle", got)
	}
	if d.inspects() != 0 {
		t.Fatalf("prune previews inspected %d objects, want none", d.inspects())
	}

	out, err := PruneVolumes(rcFor(s, nil))
	if err != nil {
		t.Fatalf("prune volumes: %v", err)
	}
	if r := out.(PruneResult); r.Deleted != 1 || r.SpaceReclaimed != 777 {
		t.Fatalf("prune volumes = %+v, want one deleted reclaiming 777", r)
	}
	if strings.Join(d.removed, ",") != "/volumes/orphan" {
		t.Fatalf("removed = %v, want only the orphan volume", d.removed)
	}
}

func TestImagePruneAllSendsDanglingFalse(t *testing.T) {
	var filters []string
	prune := func(w http.ResponseWriter, r *http.Request) {
		filters = append(filters, r.URL.Query().Get("filters"))
		_ = json.NewEncoder(w).Encode(map[string]any{"ImagesDeleted": []any{}, "SpaceReclaimed": 0})
	}
	_, s := newCountingDaemon(t, map[string]any{"POST /images/prune": prune})
	if _, err := PruneImages(rcFor(s, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := PruneImages(rcFor(s, map[string]string{"all": "true"})); err != nil {
		t.Fatal(err)
	}
	if filters[0] != "" || !strings.Contains(filters[1], `"dangling":{"false":true}`) {
		t.Fatalf("prune filters = %q, want none then dangling=false", filters)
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
