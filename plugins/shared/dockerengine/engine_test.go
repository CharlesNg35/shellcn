package dockerengine

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/volume"
	dockerclient "github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// podmanCompatAPIVersion is the Docker API version Podman's compatibility layer
// advertises. The moby client must keep negotiating at or below it, or the
// podman plugin can no longer connect.
const podmanCompatAPIVersion = "1.41"

func TestClientStillSupportsPodmanCompatAPIVersion(t *testing.T) {
	if versions.LessThan(podmanCompatAPIVersion, dockerclient.MinAPIVersion) {
		t.Fatalf("moby client MinAPIVersion=%q now exceeds Podman's Docker-compat API %q: the podman plugin will fail to negotiate. Pin a supported client API version (WithVersion) before upgrading.", dockerclient.MinAPIVersion, podmanCompatAPIVersion)
	}
}

func TestSortRowsOrdersNumericColumnsByValue(t *testing.T) {
	rows := []Row{{"name": "a", "size": int64(9)}, {"name": "b", "size": int64(1000)}, {"name": "c", "size": int64(200)}}
	plugin.SortRows(rows, []plugin.SortKey{{Field: "size"}})
	want := []any{int64(9), int64(200), int64(1000)}
	for i := range want {
		if rows[i]["size"] != want[i] {
			t.Fatalf("ascending size sort = %v %v %v, want %v", rows[0]["size"], rows[1]["size"], rows[2]["size"], want)
		}
	}
	plugin.SortRows(rows, []plugin.SortKey{{Field: "size", Desc: true}})
	if rows[0]["size"] != int64(1000) {
		t.Fatalf("descending size sort head = %v, want 1000", rows[0]["size"])
	}
}

func TestVolumeRowUsesDiskUsageSize(t *testing.T) {
	rows := VolumeRows(
		[]volume.Volume{{Name: "data"}, {Name: "unsized"}},
		volumeRefs{"data": {"web"}},
		map[string]int64{"data": 1234},
	)
	byName := map[string]Row{}
	for _, r := range rows {
		byName[r["name"].(string)] = r
	}
	if byName["data"]["size"] != int64(1234) {
		t.Fatalf("data size = %v, want 1234", byName["data"]["size"])
	}
	if byName["unsized"]["size"] != int64(-1) {
		t.Fatalf("unsized volume = %v, want -1", byName["unsized"]["size"])
	}
}

func TestContainerEventKind(t *testing.T) {
	cases := []struct {
		action  events.Action
		evType  string
		state   string
		emitted bool
	}{
		{events.ActionCreate, "added", "created", true},
		{events.ActionDestroy, "deleted", "", true},
		{events.ActionDie, "updated", "exited", true},
		{events.ActionStop, "updated", "exited", true},
		{events.ActionStart, "updated", "running", true},
		{events.ActionExecStart, "", "", false},
		{events.ActionAttach, "", "", false},
	}
	for _, c := range cases {
		evType, state, ok := containerEventKind(c.action)
		if ok != c.emitted || evType != c.evType || state != c.state {
			t.Fatalf("%s => (%q,%q,%v), want (%q,%q,%v)", c.action, evType, state, ok, c.evType, c.state, c.emitted)
		}
	}
}

func TestExecCommandsFallbackOnlyForDefaultShell(t *testing.T) {
	defaults := execCommands("")
	if len(defaults) != 3 || defaults[0][0] != "/bin/sh" || defaults[1][0] != "/bin/bash" || defaults[2][0] != "/busybox/sh" {
		t.Fatalf("default exec commands = %v", defaults)
	}
	explicit := execCommands("echo ready")
	if len(explicit) != 1 || explicit[0][0] != "/bin/sh" || explicit[0][2] != "echo ready" {
		t.Fatalf("explicit exec commands = %v", explicit)
	}
}

func TestNetworkCreateDriverIsSelect(t *testing.T) {
	schema := NetworkCreateSchema()
	driver := requireSchemaField(t, schema, "driver")
	if driver.Type != plugin.FieldSelect {
		t.Fatalf("driver field type = %q, want select", driver.Type)
	}
	if driver.Default != "bridge" {
		t.Fatalf("driver default = %#v, want bridge", driver.Default)
	}
	got := make([]any, 0, len(driver.Options))
	for _, option := range driver.Options {
		got = append(got, option.Value)
	}
	want := []any{"bridge", "overlay", "macvlan", "ipvlan"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("driver options = %#v, want %#v", got, want)
	}
	if err := schema.ValidateValues(map[string]any{"name": "app", "driver": "bridge"}, nil); err != nil {
		t.Fatalf("schema rejected bridge driver: %v", err)
	}
	if err := schema.ValidateValues(map[string]any{"name": "app", "driver": "not-a-driver"}, nil); err == nil {
		t.Fatal("schema accepted an unknown network driver")
	}
}

func TestPodmanNetworkCreateDriverAllowsPluginNames(t *testing.T) {
	schema := PodmanNetworkCreateSchema()
	driver := requireSchemaField(t, schema, "driver")
	if driver.Type != plugin.FieldAutocomplete {
		t.Fatalf("podman driver field type = %q, want autocomplete", driver.Type)
	}
	got := make([]any, 0, len(driver.Options))
	for _, option := range driver.Options {
		got = append(got, option.Value)
	}
	want := []any{"bridge", "macvlan", "ipvlan"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("podman driver options = %#v, want %#v", got, want)
	}
	if err := schema.ValidateValues(map[string]any{"name": "app", "driver": "custom-netavark-plugin"}, nil); err != nil {
		t.Fatalf("podman schema should allow custom driver names: %v", err)
	}
}

func TestVolumeDriverAndContainerNetworkUseAutocomplete(t *testing.T) {
	volumeDriver := requireSchemaField(t, VolumeCreateSchema(), "driver")
	if volumeDriver.Type != plugin.FieldAutocomplete || volumeDriver.Default != "local" {
		t.Fatalf("volume driver field = %#v, want local autocomplete", volumeDriver)
	}
	if err := VolumeCreateSchema().ValidateValues(map[string]any{"name": "data", "driver": "custom-volume-plugin"}, nil); err != nil {
		t.Fatalf("volume schema should allow custom driver names: %v", err)
	}
	if err := VolumeCreateSchema().ValidateValues(map[string]any{"name": "bad name", "driver": "local"}, nil); err == nil {
		t.Fatal("volume schema accepted a whitespace-bearing name")
	}

	containerNetwork := requireSchemaField(t, CreateContainerSchema(), "network")
	if containerNetwork.Type != plugin.FieldAutocomplete {
		t.Fatalf("container network field type = %q, want autocomplete", containerNetwork.Type)
	}
	containerImage := requireSchemaField(t, CreateContainerSchema(), "image")
	if containerImage.Type != plugin.FieldAutocomplete {
		t.Fatalf("container image field type = %q, want autocomplete", containerImage.Type)
	}
	pullImage := requireSchemaField(t, ImagePullSchema(), "image")
	if pullImage.Type != plugin.FieldAutocomplete {
		t.Fatalf("pull image field type = %q, want autocomplete", pullImage.Type)
	}
	got := make([]any, 0, len(containerNetwork.Options))
	for _, option := range containerNetwork.Options {
		got = append(got, option.Value)
	}
	want := []any{"bridge", "host", "none"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("container network options = %#v, want %#v", got, want)
	}
}

func TestStreamSchemasConstrainTerminalAndLogInputs(t *testing.T) {
	logTail := requireSchemaField(t, LogsSchema(), "tail")
	if logTail.Default != "200" {
		t.Fatalf("log tail default = %#v, want 200", logTail.Default)
	}
	for _, bad := range []string{"-1", "10001", "1e3", "all lines"} {
		if err := LogsSchema().ValidateValues(map[string]any{"tail": bad}, nil); err == nil {
			t.Fatalf("logs schema accepted tail %q", bad)
		}
	}
	for _, ok := range []string{"0", "200", "10000", "all"} {
		if err := LogsSchema().ValidateValues(map[string]any{"tail": ok}, nil); err != nil {
			t.Fatalf("logs schema rejected tail %q: %v", ok, err)
		}
	}
	for _, ok := range []string{"15m", "1h30m", "2026-06-13T12:00:00Z", "2026-06-13T12:00:00.5+02:00"} {
		if err := LogsSchema().ValidateValues(map[string]any{"since": ok}, nil); err != nil {
			t.Fatalf("logs schema rejected since %q: %v", ok, err)
		}
	}
	if err := LogsSchema().ValidateValues(map[string]any{"since": "5m; rm"}, nil); err == nil {
		t.Fatal("logs schema accepted a malformed since")
	}

	cols := requireSchemaField(t, ExecSchema(), "cols")
	rows := requireSchemaField(t, ExecSchema(), "rows")
	if cols.Default != 80 || rows.Default != 24 {
		t.Fatalf("exec defaults = %#v/%#v, want 80/24", cols.Default, rows.Default)
	}
	if err := ExecSchema().ValidateValues(map[string]any{"cols": float64(10), "rows": float64(24)}, nil); err == nil {
		t.Fatal("exec schema accepted too few columns")
	}
}

func TestContainerStatsConfigUsesHumanReadableByteUnits(t *testing.T) {
	cfg := ContainerStatsConfig()
	units := make(map[string]string, len(cfg.Stats))
	for _, stat := range cfg.Stats {
		units[stat.Key] = stat.Unit
	}
	for _, key := range []string{"netRx", "netTx", "blockRead", "blockWrite"} {
		if units[key] != "bytes" {
			t.Fatalf("%s unit = %q, want bytes", key, units[key])
		}
	}
	if units["cpuPct"] != "%" {
		t.Fatalf("cpuPct unit = %q, want %%", units["cpuPct"])
	}
}

func TestContainerMemoryChartWarnsRelativeToTheLimit(t *testing.T) {
	for _, s := range ContainerStatsConfig().Series {
		if s.Key != "memUsed" {
			continue
		}
		if s.ThresholdOf != "memLimit" || s.WarnAt == nil || *s.WarnAt != 80 || s.CriticalAt == nil || *s.CriticalAt != 95 {
			t.Fatalf("memUsed series = %+v, want 80%%/95%% of memLimit", s)
		}
		return
	}
	t.Fatal("no memUsed series")
}

func TestEngineShellCreateOptionsMountDockerSocket(t *testing.T) {
	opts := DockerCLI.createOptions(endpoint{network: "unix", address: "/run/docker.sock"})
	if opts.Name != DockerCLI.Name {
		t.Fatalf("shell container name = %q, want %q", opts.Name, DockerCLI.Name)
	}
	if opts.Config.Image != DockerCLI.Image {
		t.Fatalf("shell image = %q, want %q", opts.Config.Image, DockerCLI.Image)
	}
	if fmt.Sprint(opts.Config.Cmd) != fmt.Sprint([]string{"/bin/sh", "-c", engineShellKeepalive}) {
		t.Fatalf("shell command = %#v", opts.Config.Cmd)
	}
	if !opts.Config.OpenStdin || !opts.Config.Tty {
		t.Fatalf("shell tty/stdin = %v/%v, want true/true", opts.Config.Tty, opts.Config.OpenStdin)
	}
	if got := opts.Config.Labels[DockerCLI.Label]; got != "true" {
		t.Fatalf("shell label = %q, want true", got)
	}
	if got := opts.Config.Env; fmt.Sprint(got) != fmt.Sprint([]string{"DOCKER_HOST=unix:///var/run/docker.sock", "HOME=" + engineShellHome}) {
		t.Fatalf("shell env = %#v", got)
	}
	if opts.Config.WorkingDir != engineShellHome {
		t.Fatalf("shell working dir = %q, want %q", opts.Config.WorkingDir, engineShellHome)
	}
	if got := opts.HostConfig.Binds; fmt.Sprint(got) != fmt.Sprint([]string{"/run/docker.sock:/var/run/docker.sock:rw"}) {
		t.Fatalf("shell binds = %#v", got)
	}
	if opts.HostConfig.RestartPolicy.Name != "unless-stopped" {
		t.Fatalf("shell restart policy = %q, want unless-stopped", opts.HostConfig.RestartPolicy.Name)
	}
}

func TestEngineShellCreateOptionsUsesTCPDockerHost(t *testing.T) {
	opts := DockerCLI.createOptions(endpoint{network: "tcp", address: "docker.internal:2375"})
	if len(opts.HostConfig.Binds) != 0 {
		t.Fatalf("tcp shell should not bind mount a socket: %#v", opts.HostConfig.Binds)
	}
	if got := opts.Config.Env; fmt.Sprint(got) != fmt.Sprint([]string{"DOCKER_HOST=tcp://docker.internal:2375", "HOME=" + engineShellHome}) {
		t.Fatalf("tcp shell env = %#v", got)
	}
}

func TestExecCreateOptionsUsesWorkingDir(t *testing.T) {
	opts := execCreateOptions([]string{"/bin/sh"}, 90, 30, "  /root  ")
	if opts.WorkingDir != engineShellHome {
		t.Fatalf("exec working dir = %q, want %q", opts.WorkingDir, engineShellHome)
	}
	if !opts.AttachStdin || !opts.AttachStdout || !opts.AttachStderr || !opts.TTY {
		t.Fatalf("exec attach/tty flags were not set: %#v", opts)
	}
	if opts.ConsoleSize.Width != 90 || opts.ConsoleSize.Height != 30 {
		t.Fatalf("exec console size = %dx%d, want 90x30", opts.ConsoleSize.Width, opts.ConsoleSize.Height)
	}
}

func TestExecCreateOptionsLeavesWorkingDirEmptyByDefault(t *testing.T) {
	opts := execCreateOptions([]string{"/bin/sh"}, 80, 24, "")
	if opts.WorkingDir != "" {
		t.Fatalf("default exec working dir = %q, want empty", opts.WorkingDir)
	}
}

func requireSchemaField(t *testing.T, schema *plugin.Schema, key string) *plugin.Field {
	t.Helper()
	for i := range schema.Groups {
		for j := range schema.Groups[i].Fields {
			field := &schema.Groups[i].Fields[j]
			if field.Key == key {
				return field
			}
		}
	}
	t.Fatalf("schema missing %q field", key)
	return nil
}

func TestResourceEventDieKeepsContainerListedAsExited(t *testing.T) {
	ev := resourceEventFromDocker(events.Message{
		Action: events.ActionDie,
		Actor:  events.Actor{ID: "abc123", Attributes: map[string]string{"name": "web"}},
	})
	if ev == nil || ev.Type != "updated" {
		t.Fatalf("die event = %+v, want updated", ev)
	}
	res := ev.Resource.(Row)
	if res["state"] != "exited" {
		t.Fatalf("die state = %v, want exited", res["state"])
	}
}

func TestSharedStatusSeveritiesUseRendererKeys(t *testing.T) {
	if UsageSeverities()["in use"] == "" || UsageSeverities()["unused"] == "" || UsageSeverities()["unknown"] == "" {
		t.Fatalf("usage severities should use normalized renderer keys: %+v", UsageSeverities())
	}
	if ComposeSeverities()["running"] == "" || ComposeSeverities()["partial"] == "" || ComposeSeverities()["stopped"] == "" {
		t.Fatalf("compose severities should use normalized renderer keys: %+v", ComposeSeverities())
	}
}

func TestRoutesAgainstFakeDockerDaemon(t *testing.T) {
	srv, calls := fakeDockerDaemon(t)
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Transport: plugin.TransportAgent,
		Config:    map[string]any{"endpoint_type": "tcp", "host": host, "port": mustPort(t, port)},
		Net:       directNet{},
	}, "/var/run/docker.sock")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()

	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, sess, nil, url.Values{}, nil)
	got, err := ListContainers(rc)
	if err != nil {
		t.Fatalf("list containers: %v", err)
	}
	page := got.(plugin.Page[Row])
	if len(page.Items) != 1 || page.Items[0]["name"] != "web" {
		t.Fatalf("container page unexpected: %+v", page.Items)
	}

	inspectRC := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, sess, map[string]string{"id": "abc123"}, url.Values{}, nil)
	doc, err := InspectContainer(inspectRC)
	if err != nil {
		t.Fatalf("inspect container: %v", err)
	}
	asMap := doc.(map[string]any)
	if asMap["Name"] != "/web" {
		t.Fatalf("inspect name = %#v", asMap["Name"])
	}

	overview, err := ContainerOverview(inspectRC)
	if err != nil {
		t.Fatalf("container overview: %v", err)
	}
	if fmt.Sprint(overview.(Row)["name"]) != "web" || fmt.Sprint(overview.(Row)["state"]) != "running" {
		t.Fatalf("container overview unexpected: %+v", overview)
	}
	if fmt.Sprint(overview.(Row)["ports"]) != "127.0.0.1:8080->80/tcp" || overview.(Row)["mounts"] != 1 {
		t.Fatalf("container overview ports/mounts unexpected: %+v", overview)
	}
	links, _ := overview.(Row)[plugin.RowLinks].(map[string]plugin.ResourceIdentity)
	if links["image"] != (plugin.ResourceIdentity{Kind: "image", Name: "sha256:img", UID: "sha256:img"}) {
		t.Fatalf("container overview image link = %+v", links["image"])
	}
	if links["composeProject"] != (plugin.ResourceIdentity{Kind: "compose", Name: "demo", UID: "demo"}) {
		t.Fatalf("container overview compose link = %+v", links["composeProject"])
	}

	volumes, err := ListVolumes(rc)
	if err != nil {
		t.Fatalf("list volumes: %v", err)
	}
	volumePage := volumes.(plugin.Page[Row])
	if len(volumePage.Items) != 2 {
		t.Fatalf("volume rows = %+v, want two rows", volumePage.Items)
	}
	volumeByName := map[string]Row{}
	for _, row := range volumePage.Items {
		volumeByName[fmt.Sprint(row["name"])] = row
	}
	if got := volumeByName["data"]; got["status"] != "In use" || got["refs"] != int64(1) {
		t.Fatalf("data volume row = %+v, want In use with one ref", got)
	}
	if got := volumeByName["scratch"]; got["status"] != "Unused" || got["refs"] != int64(0) {
		t.Fatalf("scratch volume row = %+v, want Unused with zero refs", got)
	}

	volumeRC := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, sess, map[string]string{"id": "data"}, url.Values{}, nil)
	volumeOverview, err := VolumeOverview(volumeRC)
	if err != nil {
		t.Fatalf("volume overview: %v", err)
	}
	if got := volumeOverview.(Row); got["status"] != "In use" || got["refs"] != int64(1) {
		t.Fatalf("volume overview row = %+v, want In use with one ref", got)
	}

	mounts, err := ContainerMounts(inspectRC)
	if err != nil {
		t.Fatalf("container mounts: %v", err)
	}
	mountPage := mounts.(plugin.Page[Row])
	if len(mountPage.Items) != 1 || mountPage.Items[0]["destination"] != "/usr/share/nginx/html" || mountPage.Items[0]["rw"] != false {
		t.Fatalf("container mounts unexpected: %+v", mountPage.Items)
	}

	composeRC := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, sess, map[string]string{"project": "demo"}, url.Values{}, nil)
	services, err := ComposeServices(composeRC)
	if err != nil {
		t.Fatalf("compose services: %v", err)
	}
	servicePage := services.(plugin.Page[Row])
	if len(servicePage.Items) != 1 || servicePage.Items[0]["name"] != "web" || servicePage.Items[0]["running"] != 1 {
		t.Fatalf("compose services unexpected: %+v", servicePage.Items)
	}

	if _, err := StartContainer(inspectRC); err != nil {
		t.Fatalf("start container: %v", err)
	}
	if !calls["POST /containers/abc123/start"] {
		t.Fatalf("start endpoint not called: %+v", calls)
	}

	createBody := `{"name":"api","image":"nginx:latest","pull":false,"start":true,"command":"nginx -g 'daemon off;'","env":"APP_ENV=test","ports":"8080:80/tcp","binds":"/srv/app:/app:ro","network":"bridge","restart":"unless-stopped"}`
	createRC := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, sess, nil, url.Values{}, []byte(createBody))
	created, err := CreateContainer(createRC)
	if err != nil {
		t.Fatalf("create container: %v", err)
	}
	createResult := created.(CreateContainerResult)
	if !createResult.OK || createResult.ID != "def456789abc" || !createResult.Started {
		t.Fatalf("create result unexpected: %+v", createResult)
	}
	if !calls["POST /containers/create"] || !calls["POST /containers/def456789abcdef/start"] {
		t.Fatalf("create/start endpoints not called: %+v", calls)
	}
}

func fakeSession(t *testing.T) *Session {
	t.Helper()
	srv, _ := fakeDockerDaemon(t)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Transport: plugin.TransportAgent,
		Config:    map[string]any{"endpoint_type": "tcp", "host": host, "port": mustPort(t, port)},
		Net:       directNet{},
	}, "/var/run/docker.sock")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	s, err := Unwrap(sess)
	if err != nil {
		t.Fatalf("Unwrap: %v", err)
	}
	return s
}

func TestImageResourceEventKeepsUsageStatus(t *testing.T) {
	s := fakeSession(t)
	ev := imageResourceEvent(context.Background(), s, events.Message{
		Type:   events.ImageEventType,
		Action: events.ActionTag,
		Actor:  events.Actor{ID: "sha256:img"},
	})
	if ev == nil || ev.Type != "updated" {
		t.Fatalf("image tag event = %+v, want updated", ev)
	}
	row := ev.Resource.(Row)
	if row["status"] != "In use" || row["containers"] != int64(1) {
		t.Fatalf("image event row = %+v, want In use with one container", row)
	}
}

func TestImageResourceEventResolvesPullReference(t *testing.T) {
	s := fakeSession(t)
	// A pull event carries the image reference in Actor.ID, not the digest, so
	// the row must still be found via RepoTags.
	ev := imageResourceEvent(context.Background(), s, events.Message{
		Type:   events.ImageEventType,
		Action: events.ActionPull,
		Actor:  events.Actor{ID: "nginx:latest", Attributes: map[string]string{"name": "nginx"}},
	})
	if ev == nil || ev.Type != "updated" {
		t.Fatalf("image pull event = %+v, want updated", ev)
	}
	row := ev.Resource.(Row)
	if row["id"] != "sha256:img" || row["status"] != "In use" {
		t.Fatalf("pulled image row = %+v, want sha256:img In use", row)
	}
}

func TestObjectEventKeepsComposeProjectOnMemberDestroy(t *testing.T) {
	s := fakeSession(t)
	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, s, nil, url.Values{}, nil)
	ev := objectEventForDocker(rc, s, eventKindCompose, "demo", events.Message{
		Type:   events.ContainerEventType,
		Action: events.ActionDestroy,
		Actor:  events.Actor{ID: "abc123", Attributes: map[string]string{ComposeProjectLabel: "demo"}},
	})
	if ev == nil || ev.Type != "updated" {
		t.Fatalf("compose member destroy event = %+v, want updated", ev)
	}
	ev = objectEventForDocker(rc, s, eventKindCompose, "ghost", events.Message{
		Type:   events.ContainerEventType,
		Action: events.ActionDestroy,
		Actor:  events.Actor{ID: "zzz", Attributes: map[string]string{ComposeProjectLabel: "ghost"}},
	})
	if ev == nil || ev.Type != "deleted" {
		t.Fatalf("vanished compose project event = %+v, want deleted", ev)
	}
}

// TestOverviewAndVolumeListShareDaemonEnumerations pins the cost of two hot paths:
// the overview tick reads counts from /info rather than listing every container
// and image, and repeated volume pages reuse one container walk and one disk-usage
// call.
func TestOverviewAndVolumeListShareDaemonEnumerations(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := dockerAPIPath(r.URL.Path)
		mu.Lock()
		counts[p]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch p {
		case "/_ping":
			w.Header().Set("Api-Version", "1.54")
			_, _ = w.Write([]byte("OK"))
		case "/info":
			_ = json.NewEncoder(w).Encode(map[string]any{"Containers": 12, "ContainersRunning": 5, "Images": 40})
		case "/volumes":
			_ = json.NewEncoder(w).Encode(map[string]any{"Volumes": []map[string]any{
				{"Name": "data", "Driver": "local", "Scope": "local"},
			}})
		case "/networks":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "net1", "Name": "bridge"}})
		case "/containers/json":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"Id":     "abc123",
				"Names":  []string{"/web"},
				"Mounts": []map[string]any{{"Type": "volume", "Name": "data"}},
			}})
		case "/system/df":
			_ = json.NewEncoder(w).Encode(map[string]any{"VolumeUsage": map[string]any{"Items": []map[string]any{
				{"Name": "data", "UsageData": map[string]any{"Size": 2048, "RefCount": 1}},
			}}})
		default:
			t.Errorf("unexpected docker request %s %s", r.Method, p)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Transport: plugin.TransportAgent,
		Config:    map[string]any{"endpoint_type": "tcp", "host": host, "port": mustPort(t, port)},
		Net:       directNet{},
	}, "/var/run/docker.sock")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	s, err := Unwrap(sess)
	if err != nil {
		t.Fatalf("Unwrap: %v", err)
	}

	frame := engineFrame(context.Background(), s)
	if frame["containers"] != 12 || frame["running"] != 5 || frame["stopped"] != 7 || frame["images"] != 40 {
		t.Fatalf("overview frame = %+v, want counts sourced from /info", frame)
	}
	if frame["volumes"] != 1 || frame["networks"] != 1 {
		t.Fatalf("overview frame = %+v, want one volume and one network", frame)
	}

	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, sess, nil, url.Values{}, nil)
	for i := 0; i < 3; i++ {
		page, err := ListVolumes(rc)
		if err != nil {
			t.Fatalf("list volumes: %v", err)
		}
		rows := page.(plugin.Page[Row]).Items
		if len(rows) != 1 || rows[0]["size"] != int64(2048) || rows[0]["refs"] != int64(1) {
			t.Fatalf("volume rows = %+v, want one row sized from disk usage", rows)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if counts["/images/json"] != 0 {
		t.Fatalf("image list called %d times, want none", counts["/images/json"])
	}
	if counts["/containers/json"] != 1 || counts["/system/df"] != 1 {
		t.Fatalf("container list called %d times and disk usage %d times, want one each", counts["/containers/json"], counts["/system/df"])
	}
}

type directNet struct{}

func (directNet) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (directNet) HTTP() (string, http.RoundTripper, bool) { return "", nil, false }

func mustPort(t *testing.T, port string) int {
	t.Helper()
	var n int
	if _, err := fmt.Sscanf(port, "%d", &n); err != nil {
		t.Fatalf("parse port %q: %v", port, err)
	}
	return n
}

func fakeDockerDaemon(t *testing.T) (*httptest.Server, map[string]bool) {
	t.Helper()
	calls := map[string]bool{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := dockerAPIPath(r.URL.Path)
		calls[r.Method+" "+p] = true
		w.Header().Set("Content-Type", "application/json")
		switch {
		case p == "/_ping":
			w.Header().Set("Api-Version", "1.54")
			_, _ = w.Write([]byte("OK"))
		case p == "/version":
			_ = json.NewEncoder(w).Encode(map[string]string{"Version": "28.5.2"})
		case p == "/containers/json":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"Id":      "abc123",
				"Names":   []string{"/web"},
				"Image":   "nginx:latest",
				"ImageID": "sha256:img",
				"Command": "nginx",
				"Created": float64(1710000000),
				"State":   "running",
				"Status":  "Up 2 minutes",
				"Labels":  map[string]string{"com.docker.compose.project": "demo", "com.docker.compose.service": "web"},
				"Mounts": []map[string]any{{
					"Type":        "volume",
					"Name":        "data",
					"Source":      "/var/lib/docker/volumes/data/_data",
					"Destination": "/data",
				}},
			}})
		case p == "/containers/abc123/json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":    "abc123",
				"Name":  "/web",
				"Image": "sha256:img",
				"Config": map[string]any{
					"Tty":    false,
					"Env":    []string{"APP_ENV=prod"},
					"Labels": map[string]string{"com.docker.compose.project": "demo", "com.docker.compose.service": "web"},
				},
				"State": map[string]any{"Status": "running", "Running": true},
				"NetworkSettings": map[string]any{
					"Ports": map[string]any{
						"80/tcp": []map[string]any{{"HostIp": "127.0.0.1", "HostPort": "8080"}},
					},
				},
				"Mounts": []map[string]any{{
					"Type":        "bind",
					"Source":      "/srv/site",
					"Destination": "/usr/share/nginx/html",
					"Mode":        "ro",
					"RW":          false,
				}},
			})
		case p == "/images/json":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "sha256:img", "RepoTags": []string{"nginx:latest"}, "Size": 1234, "Created": 1710000000, "Containers": 1}})
		case p == "/volumes":
			_ = json.NewEncoder(w).Encode(map[string]any{"Volumes": []map[string]any{
				{"Name": "data", "Driver": "local", "Mountpoint": "/var/lib/docker/volumes/data", "Scope": "local"},
				{"Name": "scratch", "Driver": "local", "Mountpoint": "/var/lib/docker/volumes/scratch", "Scope": "local"},
			}})
		case p == "/volumes/data":
			_ = json.NewEncoder(w).Encode(map[string]any{"Name": "data", "Driver": "local", "Mountpoint": "/var/lib/docker/volumes/data", "Scope": "local"})
		case p == "/networks":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "net1", "Name": "bridge", "Driver": "bridge", "Scope": "local"}})
		case r.Method == http.MethodPost && p == "/containers/abc123/start":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && p == "/containers/create":
			if got := r.URL.Query().Get("name"); got != "api" {
				t.Errorf("container create name query = %q, want api", got)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode create body: %v", err)
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if body["Image"] != "nginx:latest" {
				t.Errorf("create image = %#v", body["Image"])
			}
			env, _ := body["Env"].([]any)
			if len(env) != 1 || env[0] != "APP_ENV=test" {
				t.Errorf("create env = %#v", body["Env"])
			}
			cmd, _ := body["Cmd"].([]any)
			if len(cmd) != 3 || cmd[2] != "daemon off;" {
				t.Errorf("create command = %#v", body["Cmd"])
			}
			host, _ := body["HostConfig"].(map[string]any)
			if host["NetworkMode"] != "bridge" {
				t.Errorf("network mode = %#v", host["NetworkMode"])
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "def456789abcdef", "Warnings": []string{"created"}})
		case r.Method == http.MethodPost && p == "/containers/def456789abcdef/start":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Logf("unexpected docker request %s %s", r.Method, p)
			http.NotFound(w, r)
		}
	})
	return httptest.NewServer(h), calls
}

var versionPrefix = regexp.MustCompile(`^/v[0-9]+\.[0-9]+`)

func dockerAPIPath(path string) string {
	return versionPrefix.ReplaceAllString(path, "")
}

func TestPodmanShellRunsPodmanAsAClientOfTheService(t *testing.T) {
	opts := PodmanCLI.createOptions(endpoint{network: "unix", address: "/run/user/1000/podman/podman.sock"})
	if opts.Name != "shellcn-podman-shell" || opts.Config.Image != PodmanCLI.Image {
		t.Fatalf("podman shell = %q from %q", opts.Name, opts.Config.Image)
	}
	if got := fmt.Sprint(opts.Config.Env); got != fmt.Sprint([]string{"CONTAINER_HOST=unix:///run/podman/podman.sock", "HOME=" + engineShellHome}) {
		t.Fatalf("podman shell env = %s", got)
	}
	if got := fmt.Sprint(opts.HostConfig.Binds); got != fmt.Sprint([]string{"/run/user/1000/podman/podman.sock:/run/podman/podman.sock:rw"}) {
		t.Fatalf("podman shell binds = %s", got)
	}
	tcp := PodmanCLI.createOptions(endpoint{network: "tcp", address: "podman.internal:8888"})
	if got := fmt.Sprint(tcp.Config.Env); got != fmt.Sprint([]string{"CONTAINER_HOST=tcp://podman.internal:8888", "HOME=" + engineShellHome}) || tcp.HostConfig.Binds != nil {
		t.Fatalf("podman shell over tcp: env %s binds %v", got, tcp.HostConfig.Binds)
	}
}

func TestEnginesDeclareTheirShell(t *testing.T) {
	for _, e := range []Engine{{Prefix: "docker", Title: "Docker", Shell: &DockerCLI}, {Prefix: "podman", Title: "Podman", Shell: &PodmanCLI}} {
		if got := e.HeaderActions(); len(got) != 1 || got[0] != e.Prefix+".engine.shell" {
			t.Errorf("%s header actions = %v", e.Prefix, got)
		}
	}
	if got := (Engine{Prefix: "x", Title: "X"}).HeaderActions(); got != nil {
		t.Errorf("an engine without a shell declares %v", got)
	}
}
