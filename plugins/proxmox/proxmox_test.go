package proxmox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/proxmox/pvefake"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestManifestValidates(t *testing.T) {
	p := New()
	if err := plugin.Validate(p.Manifest(), p.Routes()); err != nil {
		t.Fatalf("manifest invalid: %v", err)
	}
}

func TestTerminalRecordingIsAuthoritative(t *testing.T) {
	for _, cap := range New().Manifest().Recording {
		if cap.Class != plugin.RecordingTerminal {
			continue
		}
		if !cap.Authoritative {
			t.Fatalf("terminal recording must be authoritative: %+v", cap)
		}
		return
	}
	t.Fatal("terminal recording capability missing")
}

func TestMapErrClassifiesProxmoxAPIFailures(t *testing.T) {
	if err := mapErr(errors.New("500 could not activate storage 'rpool2-storage'")); !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("storage activation error = %v, want ErrUnavailable", err)
	}
	if err := mapErr(errors.New("bad request: 400 Bad Request - invalid mode")); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("bad request error = %v, want ErrInvalidInput", err)
	}
	if err := mapErr(fmt.Errorf("request stopped: %w", context.Canceled)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled error = %v, want context.Canceled", err)
	}
}

func TestStorageStatusReflectsActivation(t *testing.T) {
	cases := []struct {
		name string
		st   plugin.TableRow
		want string
	}{
		{"cluster reported", plugin.TableRow{"status": "unavailable"}, "unavailable"},
		{"node active", plugin.TableRow{"active": float64(1)}, "online"},
		{"node inactive", plugin.TableRow{"active": float64(0)}, "inactive"},
		{"node disabled", plugin.TableRow{"enabled": float64(0), "active": float64(0)}, "disabled"},
		{"unknown", plugin.TableRow{}, "available"},
	}
	for _, tc := range cases {
		if got := storageStatus(tc.st); got != tc.want {
			t.Fatalf("%s: storageStatus = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestStorageActivationFailedDetection(t *testing.T) {
	operational := []string{
		"unavailable: proxmox api: 500 could not activate storage 'nvme-storage', zfs error: cannot import 'nvme-storage': no such pool available",
		"500 storage 'x' is not online",
	}
	for _, msg := range operational {
		if !storageActivationFailed(errors.New(msg)) {
			t.Fatalf("expected operational classification for %q", msg)
		}
	}
	transport := []string{
		"unavailable: proxmox api: 500 Internal Server Error",
		"not found: 404 Not Found",
	}
	for _, msg := range transport {
		if storageActivationFailed(errors.New(msg)) {
			t.Fatalf("did not expect operational classification for %q", msg)
		}
	}
}

func TestStorageContentToleratesInactiveStorage(t *testing.T) {
	srv := fakeProxmox(t)
	defer srv.Close()

	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	t.Run("active storage lists content", func(t *testing.T) {
		page := callList(t, sess, listStorageContent, map[string]string{"node": "pve", "storage": "local"})
		if len(page.Items) != 1 {
			t.Fatalf("content rows = %+v", page.Items)
		}
	})

	t.Run("inactive storage yields empty page not error", func(t *testing.T) {
		result, err := listStorageContent(newRC(sess, map[string]string{"node": "pve", "storage": "nvme-storage"}))
		if err != nil {
			t.Fatalf("inactive storage should not error the panel: %v", err)
		}
		page := result.(plugin.Page[plugin.TableRow])
		if len(page.Items) != 0 {
			t.Fatalf("inactive storage content = %+v, want empty", page.Items)
		}
	})
}

func TestNodeStorageTabIsNodeScoped(t *testing.T) {
	var storageTab *plugin.Panel
	for _, r := range New().Manifest().Resources {
		if r.Kind != "node" {
			continue
		}
		for i := range r.Detail.Tabs {
			if r.Detail.Tabs[i].Key == "storage" {
				storageTab = &r.Detail.Tabs[i]
			}
		}
	}
	if storageTab == nil || storageTab.Source == nil {
		t.Fatalf("node storage tab missing source")
	}
	if storageTab.Source.RouteID != "proxmox.node.storage" {
		t.Fatalf("node storage route = %q", storageTab.Source.RouteID)
	}
	if storageTab.Source.Params["node"] != "${resource.uid}" {
		t.Fatalf("node storage params = %+v", storageTab.Source.Params)
	}
}

func TestParseConnectOptions(t *testing.T) {
	cases := []struct {
		name    string
		cfg     map[string]any
		wantErr bool
		check   func(connectOptions) bool
	}{
		{
			name: "token",
			cfg:  map[string]any{"host": "pve", "auth": "token", "token_id": "root@pam!ci", "token_secret": "s"},
			check: func(o connectOptions) bool {
				return o.Method == authToken && o.TokenID == "root@pam!ci" && o.Addr == "pve:8006"
			},
		},
		{
			name:  "password",
			cfg:   map[string]any{"host": "pve", "port": float64(443), "auth": "password", "username": "root@pam", "password": "p"},
			check: func(o connectOptions) bool { return o.Method == authPassword && o.Addr == "pve:443" },
		},
		{
			name: "credential",
			cfg: map[string]any{
				"host": "pve", "auth": "credential",
			},
			check: func(o connectOptions) bool { return o.Method == authToken && o.TokenID == "root@pam!stored" },
		},
		{name: "missing host", cfg: map[string]any{"auth": "token", "token_id": "x", "token_secret": "y"}, wantErr: true},
		{name: "token without secret", cfg: map[string]any{"host": "pve", "auth": "token", "token_id": "x"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := plugin.ConnectConfig{Config: tc.cfg}
			if tc.name == "credential" {
				cfg.Credentials = plugin.NewResolvedCredentials(plugin.CredentialBinding{
					Field: plugin.CredentialRefField,
					Credential: plugin.ResolvedCredential{Kind: CredentialProxmoxToken, Values: map[string]string{
						"token_id":     "root@pam!stored",
						"token_secret": "secret",
					}},
				})
			}
			opts, err := parseConnectOptions(cfg)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.check(opts) {
				t.Fatalf("unexpected options: %+v", opts)
			}
		})
	}
}

func TestTermFraming(t *testing.T) {
	if got := string(inputFrame([]byte("ls\n"))); got != "0:3:ls\n" {
		t.Fatalf("inputFrame = %q", got)
	}
	if got := string(resizeFrame(80, 24)); got != "1:80:24:" {
		t.Fatalf("resizeFrame = %q (want cols:rows)", got)
	}
}

func TestMetricFrame(t *testing.T) {
	guest := metricFrame(plugin.TableRow{"cpu": 0.5, "cpus": float64(4), "mem": float64(512), "maxmem": float64(1024)})
	if guest["cpu"] != 50.0 || guest["cpuTotal"] != int64(4) || guest["mem"] != 50.0 || guest["memUsed"] != int64(512) || guest["memTotal"] != int64(1024) {
		t.Fatalf("guest metric = %+v", guest)
	}
	node := metricFrame(plugin.TableRow{"cpu": 0.1, "maxcpu": float64(8), "memory": map[string]any{"used": float64(1), "total": float64(4)}})
	if node["cpu"] != 10.0 || node["cpuTotal"] != int64(8) || node["mem"] != 25.0 || node["memUsed"] != int64(1) || node["memTotal"] != int64(4) {
		t.Fatalf("node metric = %+v", node)
	}
}

func TestRoutesAgainstFakeProxmox(t *testing.T) {
	srv := fakeProxmox(t)
	defer srv.Close()

	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	t.Run("list qemu", func(t *testing.T) {
		page := callList(t, sess, listGuests("qemu"), nil)
		rows := map[string]plugin.TableRow{}
		for _, row := range page.Items {
			rows[row["name"].(string)] = row
		}
		web, tmpl := rows["web"], rows["debian-template"]
		if len(page.Items) != 2 || web == nil || tmpl == nil {
			t.Fatalf("qemu rows = %+v", page.Items)
		}
		if web["kindIcon"] != "monitor" || web["mode"] != "Instance" || web["template"] != false {
			t.Fatalf("vm presentation fields = %+v", web)
		}
		if tmpl["mode"] != "Template" || tmpl["template"] != true {
			t.Fatalf("template presentation fields = %+v", tmpl)
		}
		ref := web[plugin.RowRef].(plugin.ResourceIdentity)
		if ref.Namespace != "pve" || ref.UID != "100" {
			t.Fatalf("qemu ref = %+v", ref)
		}
	})

	t.Run("list lxc", func(t *testing.T) {
		page := callList(t, sess, listGuests("lxc"), nil)
		if len(page.Items) != 1 || page.Items[0]["name"] != "ct1" {
			t.Fatalf("lxc rows = %+v", page.Items)
		}
		if page.Items[0]["kindIcon"] != "box" || page.Items[0]["mode"] != "Instance" {
			t.Fatalf("lxc presentation fields = %+v", page.Items[0])
		}
	})

	t.Run("snapshot rows are named by the snapshot and carry their guest", func(t *testing.T) {
		page := callList(t, sess, listSnapshots("qemu"), map[string]string{"node": "pve", "vmid": "100"})
		if len(page.Items) != 1 {
			t.Fatalf("snapshot rows = %+v", page.Items)
		}
		if page.Items[0]["vmstate"] != true {
			t.Fatalf("snapshot vmstate = %+v", page.Items[0]["vmstate"])
		}
		ref := page.Items[0][plugin.RowRef].(plugin.ResourceIdentity)
		if ref.Namespace != "pve" || ref.Name != "pre-upgrade" || ref.UID != "pre-upgrade" || page.Items[0]["vmid"] != "100" {
			t.Fatalf("snapshot ref = %+v, row = %+v", ref, page.Items[0])
		}
		for _, a := range lifecycleActions("qemu") {
			for key, tmpl := range a.Params {
				field, ok := strings.CutPrefix(tmpl, "${record.")
				if ok && page.Items[0][strings.TrimSuffix(field, "}")] == nil {
					t.Errorf("%s param %s reads %s, which snapshot rows lack", a.ID, key, tmpl)
				}
			}
		}
	})

	t.Run("tree node children", func(t *testing.T) {
		result, err := treeNodes(newRC(sess, nil))
		if err != nil {
			t.Fatalf("tree: %v", err)
		}
		page := result.(plugin.Page[plugin.TreeNode])
		if len(page.Items) != 1 {
			t.Fatalf("expected one node, got %+v", page.Items)
		}
		if page.Items[0].ResourceKind != "guest" || page.Items[0].ChildrenSource != nil {
			t.Fatalf("node should open guest list without expanding: %+v", page.Items[0])
		}
		if page.Items[0].ListParams["node"] != "pve" {
			t.Fatalf("node list params = %+v", page.Items[0].ListParams)
		}
	})

	t.Run("list node guests", func(t *testing.T) {
		page := callList(t, sess, listGuests(""), map[string]string{"node": "pve"})
		if len(page.Items) != 3 {
			t.Fatalf("guest rows = %+v", page.Items)
		}
		var ref plugin.ResourceIdentity
		for _, item := range page.Items {
			candidate := item[plugin.RowRef].(plugin.ResourceIdentity)
			if candidate.Kind == "qemu" && item["name"] == "web" {
				ref = candidate
				break
			}
		}
		if ref.Kind != "qemu" || ref.Namespace != "pve" || ref.UID != "100" {
			t.Fatalf("guest ref = %+v", ref)
		}
	})

	t.Run("list node storage", func(t *testing.T) {
		page := callList(t, sess, listNodeStorage, map[string]string{"node": "pve"})
		if len(page.Items) != 2 {
			t.Fatalf("storage rows = %+v", page.Items)
		}
		var local plugin.TableRow
		for _, item := range page.Items {
			if item["name"] == "local" {
				local = item
				break
			}
		}
		if local == nil {
			t.Fatalf("local storage row missing: %+v", page.Items)
		}
		if local["usedPct"] != 10.0 {
			t.Fatalf("storage usedPct = %+v", local["usedPct"])
		}
		ref := local[plugin.RowRef].(plugin.ResourceIdentity)
		if ref.Kind != "storage" || ref.Namespace != "pve" || ref.UID != "local" {
			t.Fatalf("storage ref = %+v", ref)
		}
	})

	t.Run("backup storage options are node scoped", func(t *testing.T) {
		page := callList(t, sess, backupStorageOptions, map[string]string{"node": "pve"})
		if len(page.Items) != 1 || page.Items[0]["value"] != "local" {
			t.Fatalf("backup storage options = %+v", page.Items)
		}
	})
}

func TestTemplateUXContract(t *testing.T) {
	m := New().Manifest()
	actions := map[string]plugin.Action{}
	for _, action := range m.Actions {
		actions[action.ID] = action
	}
	for _, id := range []string{"act.qemu.start", "act.qemu.reboot", "act.qemu.migrate", "act.qemu.resize"} {
		if actions[id].VisibleWhen == nil {
			t.Fatalf("%s should be hidden for templates", id)
		}
	}
	if actions["act.qemu.clone"].VisibleWhen != nil {
		t.Fatalf("clone should remain visible for templates")
	}

	var qemu plugin.ResourceType
	for _, resource := range m.Resources {
		if resource.Kind == "qemu" {
			qemu = resource
			break
		}
	}
	if qemu.Kind == "" {
		t.Fatal("qemu resource missing")
	}
	for _, tab := range qemu.Detail.Tabs {
		switch tab.Key {
		case "metrics", "console", "snapshots":
			if tab.VisibleWhen == nil {
				t.Fatalf("%s tab should be hidden for templates", tab.Key)
			}
		case "summary", "hardware", "backups":
			if tab.VisibleWhen != nil {
				t.Fatalf("%s tab should remain visible for templates", tab.Key)
			}
		}
	}
}

func TestMigrateUsesNodeOptions(t *testing.T) {
	var field *plugin.Field
	for _, group := range migrateSchema().Groups {
		for i := range group.Fields {
			if group.Fields[i].Key == "target" {
				field = &group.Fields[i]
			}
		}
	}
	if field == nil {
		t.Fatal("target field missing")
		return
	}
	if field.Type != plugin.FieldSelect {
		t.Fatalf("target field type = %q", field.Type)
	}
	if field.OptionsSource == nil || field.OptionsSource.RouteID != "proxmox.node.options" {
		t.Fatalf("target options source = %+v", field.OptionsSource)
	}
}

func TestBackupUXContract(t *testing.T) {
	m := New().Manifest()
	actions := map[string]plugin.Action{}
	for _, action := range m.Actions {
		actions[action.ID] = action
	}
	deleteBackup := actions["act.backup.delete"]
	if deleteBackup.Label != "Delete backup" || deleteBackup.VisibleWhen == nil {
		t.Fatalf("backup delete action = %+v", deleteBackup)
	}

	var qemu plugin.ResourceType
	var node plugin.ResourceType
	for _, resource := range m.Resources {
		switch resource.Kind {
		case "qemu":
			qemu = resource
		case "node":
			node = resource
		}
	}
	if qemu.Kind == "" || node.Kind == "" {
		t.Fatalf("missing resources: qemu=%q node=%q", qemu.Kind, node.Kind)
	}
	for _, tab := range qemu.Detail.Tabs {
		if tab.Key == "backups" {
			cfg := tab.Config.(plugin.TableConfig)
			if cfg.EmptyText == "" {
				t.Fatalf("backup table missing empty text")
			}
			if len(cfg.Columns) < 4 || cfg.Columns[3].Key != "protected" {
				t.Fatalf("backup columns = %+v", cfg.Columns)
			}
			if len(cfg.RowActionIDs) != 2 || cfg.RowActionIDs[0] != "act.qemu.backup.restore" || cfg.RowActionIDs[1] != "act.backup.delete" {
				t.Fatalf("backup row actions = %+v", cfg.RowActionIDs)
			}
		}
	}
	for _, tab := range node.Detail.Tabs {
		if tab.Key == "tasks" {
			cfg := tab.Config.(plugin.TableConfig)
			if tab.Label != "Task History" || cfg.DefaultSort == nil || cfg.DefaultSort.Field != "starttime" || !cfg.DefaultSort.Desc {
				t.Fatalf("task tab/config = %+v %+v", tab.Label, cfg.DefaultSort)
			}
		}
	}
}

func TestStorageColumnsExposeCapacityUsage(t *testing.T) {
	var usedPct *plugin.Column
	for _, column := range storageColumns() {
		if column.Key == "usedPct" {
			usedPct = &column
			break
		}
	}
	if usedPct == nil {
		t.Fatal("storage columns missing usedPct")
		return
	}
	if usedPct.Type != plugin.ColumnPercent || usedPct.Precision == nil || *usedPct.Precision != 1 {
		t.Fatalf("storage usedPct column = %+v", usedPct)
	}
}

func TestSortRowsOrdersNumericColumnsByValue(t *testing.T) {
	rows := []plugin.TableRow{
		{"name": "big", "mem": numInt(float64(10_000_000_000)), "vmid": numInt(float64(100))},
		{"name": "small", "mem": numInt(float64(9_000_000_000)), "vmid": numInt(float64(9))},
	}
	plugin.SortRows(rows, []plugin.SortKey{{Field: "mem"}})
	if rows[0]["name"] != "small" || rows[1]["name"] != "big" {
		t.Fatalf("mem ascending order wrong: %v, %v", rows[0]["name"], rows[1]["name"])
	}
	plugin.SortRows(rows, []plugin.SortKey{{Field: "vmid", Desc: true}})
	if rows[0]["name"] != "big" {
		t.Fatalf("vmid descending should put vmid 100 first, got %v", rows[0]["name"])
	}
	ts := []plugin.TableRow{
		{"name": "later", "starttime": "2026-07-05T10:00:00Z"},
		{"name": "earlier", "starttime": "2026-07-05T09:00:00Z"},
	}
	plugin.SortRows(ts, []plugin.SortKey{{Field: "starttime"}})
	if ts[0]["name"] != "earlier" {
		t.Fatalf("timestamp ascending order wrong: %v first", ts[0]["name"])
	}
}

func TestBackupSchemaUsesStoragePicker(t *testing.T) {
	var field *plugin.Field
	for _, group := range backupSchema().Groups {
		for i := range group.Fields {
			if group.Fields[i].Key == "storage" {
				field = &group.Fields[i]
			}
		}
	}
	if field == nil {
		t.Fatal("storage field missing")
		return
	}
	if field.Type != plugin.FieldSelect {
		t.Fatalf("storage field type = %q", field.Type)
	}
	if field.OptionsSource == nil || field.OptionsSource.RouteID != "proxmox.node.backup_storage.options" {
		t.Fatalf("storage options source = %+v", field.OptionsSource)
	}
}

func TestGuestOverviewMemorySemantics(t *testing.T) {
	srv := fakeProxmox(t)
	defer srv.Close()

	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)
	result, err := guestOverview("qemu")(newRC(sess, map[string]string{"node": "pve", "vmid": "100"}))
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	got := result.(plugin.TableRow)
	if got["cpuTotal"] != int64(2) {
		t.Fatalf("cpuTotal = %+v, want sockets*cores", got["cpuTotal"])
	}
	if got["mem"] != int64(1073741824) || got["maxmem"] != int64(2147483648) || got["memPct"] != 50.0 {
		t.Fatalf("runtime memory fields = %+v", got)
	}
	if got["memoryConfigured"] != int64(2147483648) || got["memoryMinimum"] != int64(536870912) || got["memoryCurrent"] != int64(2147483648) {
		t.Fatalf("configured memory fields = %+v", got)
	}
}

func TestHAStateRendersHumanValue(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"unmanaged object", map[string]any{"managed": float64(0)}, ""},
		{"managed object", map[string]any{"managed": float64(1)}, "managed"},
		{"live hastate wins", map[string]any{"managed": float64(1), "hastate": "started"}, "started"},
		{"state fallback", map[string]any{"state": "error"}, "error"},
		{"string passthrough", "started", "started"},
		{"absent", nil, ""},
	}
	for _, tc := range cases {
		if got := haState(tc.in); got != tc.want {
			t.Errorf("%s: haState(%v) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestGuestOverviewRendersHAObject(t *testing.T) {
	fake := pvefake.New()
	fake.Handle("GET /nodes/pve/qemu/100/status/current", pvefake.JSON(`{"data":{"status":"running","ha":{"managed":1}}}`))
	srv := httptest.NewTLSServer(fake)
	defer srv.Close()

	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)
	result, err := guestOverview("qemu")(newRC(sess, map[string]string{"node": "pve", "vmid": "100"}))
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if got := result.(plugin.TableRow)["ha"]; got != "managed" {
		t.Fatalf("ha cell = %#v, want %q (never a raw map)", got, "managed")
	}
}

func TestPasswordSessionRefreshesExpiredTicket(t *testing.T) {
	var mu sync.Mutex
	issued, logins := 0, 0
	valid := ""
	authOK := func(r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range r.Cookies() {
			if c.Name == "PVEAuthCookie" && c.Value == valid {
				return true
			}
		}
		return false
	}
	guard := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !authOK(r) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api2/json/access/ticket", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		issued++
		logins++
		valid = fmt.Sprintf("ticket-%d", issued)
		tk := valid
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":{"ticket":%q,"CSRFPreventionToken":"csrf"}}`, tk)
	})
	mux.HandleFunc("/api2/json/version", guard(`{"data":{"version":"8.1.0","release":"8"}}`))
	mux.HandleFunc("/api2/json/nodes", guard(`{"data":[{"node":"pve","status":"online"}]}`))
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	host, port := splitHostPort(t, srv.URL)
	cfg := plugin.ConnectConfig{
		Net: directNet{},
		Config: map[string]any{
			"host": host, "port": atoi(port), "verify_tls": false,
			"auth": "password", "username": "root@pam", "password": "secret",
		},
	}
	sp, err := connect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	sess := sp.(*Session)

	mu.Lock()
	valid = "" // expire the ticket server-side
	before := logins
	mu.Unlock()

	page := callList(t, sess, listNodes, nil)
	if len(page.Items) != 1 {
		t.Fatalf("nodes after refresh = %+v", page.Items)
	}
	mu.Lock()
	after := logins
	mu.Unlock()
	if after != before+1 {
		t.Fatalf("re-login count = %d, want exactly one refresh (%d)", after, before+1)
	}
}

func TestPasswordSessionSingleFlightRelogin(t *testing.T) {
	var mu sync.Mutex
	issued, logins := 0, 0
	valid := ""
	authOK := func(r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range r.Cookies() {
			if c.Name == "PVEAuthCookie" && c.Value == valid {
				return true
			}
		}
		return false
	}
	guard := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !authOK(r) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api2/json/access/ticket", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		issued++
		logins++
		valid = fmt.Sprintf("ticket-%d", issued)
		tk := valid
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":{"ticket":%q,"CSRFPreventionToken":"csrf"}}`, tk)
	})
	mux.HandleFunc("/api2/json/version", guard(`{"data":{"version":"8.1.0","release":"8"}}`))
	mux.HandleFunc("/api2/json/nodes", guard(`{"data":[{"node":"pve","status":"online"}]}`))
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	host, port := splitHostPort(t, srv.URL)
	cfg := plugin.ConnectConfig{
		Net: directNet{},
		Config: map[string]any{
			"host": host, "port": atoi(port), "verify_tls": false,
			"auth": "password", "username": "root@pam", "password": "secret",
		},
	}
	sp, err := connect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	sess := sp.(*Session)

	mu.Lock()
	valid = "" // expire the ticket server-side
	before := logins
	mu.Unlock()

	const n = 16
	var wg sync.WaitGroup
	errs := make([]error, n)
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = listNodes(newRC(sess, nil))
		}(i)
	}
	close(start)
	wg.Wait()

	for i, e := range errs {
		if e != nil {
			t.Fatalf("concurrent list[%d]: %v", i, e)
		}
	}
	mu.Lock()
	after := logins
	mu.Unlock()
	if after != before+1 {
		t.Fatalf("re-login count = %d, want exactly one single-flight refresh (%d)", after, before+1)
	}
}

func TestProxmoxUXInformationArchitecture(t *testing.T) {
	m := New().Manifest()
	byKind := map[string]plugin.ResourceType{}
	for _, resource := range m.Resources {
		byKind[resource.Kind] = resource
	}
	if byKind["task"].List.RouteID != "proxmox.task.list" {
		t.Fatalf("task resource list = %+v", byKind["task"].List)
	}
	for _, tab := range byKind["task"].Detail.Tabs {
		if tab.Key == "log" && tab.Type != plugin.PanelTable {
			t.Fatalf("task log tab = %+v", tab)
		}
	}
	if typ := columnType(byKind["qemu"].Columns, "uptime"); typ != plugin.ColumnDuration {
		t.Fatalf("qemu uptime column type = %q, want %q", typ, plugin.ColumnDuration)
	}
	for _, tab := range byKind["qemu"].Detail.Tabs {
		if tab.Key == "summary" {
			cfg := tab.Config.(plugin.ObjectDetailConfig)
			if !hasUsageField(cfg, "cpu") || !hasUsageField(cfg, "memPct") {
				t.Fatalf("qemu summary should use generic usage fields: %+v", cfg.Sections)
			}
		}
		if tab.Key == "metrics" {
			cfg := tab.Config.(plugin.MetricsConfig)
			if len(cfg.Gauges) != 0 || len(cfg.Usage) != 2 {
				t.Fatalf("qemu metrics should prefer usage rows over duplicate gauges: %+v", cfg)
			}
			if unit := metricStatUnit(cfg, "uptime"); unit != "s" {
				t.Fatalf("qemu uptime metric unit = %q, want s", unit)
			}
			if unit := metricStatUnit(cfg, "diskRead"); unit != "bytes" {
				t.Fatalf("qemu disk read metric unit = %q, want bytes", unit)
			}
		}
		if tab.Key == "hardware" {
			cfg := tab.Config.(plugin.ObjectDetailConfig)
			if len(cfg.Sections) < 4 || cfg.Sections[2].Title != "Disks" || cfg.Sections[3].Title != "Network" {
				t.Fatalf("qemu hardware sections = %+v", cfg.Sections)
			}
		}
	}
}

func metricStatUnit(cfg plugin.MetricsConfig, key string) string {
	for _, stat := range cfg.Stats {
		if stat.Key == key {
			return stat.Unit
		}
	}
	return ""
}

func columnType(columns []plugin.Column, key string) plugin.ColumnType {
	for _, column := range columns {
		if column.Key == key {
			return column.Type
		}
	}
	return ""
}

func TestProxmoxLiveOpsUXContract(t *testing.T) {
	m := New().Manifest()
	streams := map[string]plugin.StreamKind{}
	for _, stream := range m.Streams {
		streams[stream.RouteID] = stream.Kind
	}
	for _, routeID := range []string{"proxmox.resource.watch", "proxmox.object.watch", "proxmox.timeline.watch", "proxmox.task.log.watch"} {
		if streams[routeID] != plugin.StreamResource {
			t.Fatalf("%s stream kind = %q", routeID, streams[routeID])
		}
	}

	byKind := map[string]plugin.ResourceType{}
	for _, resource := range m.Resources {
		byKind[resource.Kind] = resource
	}
	if byKind["overview"].Detail.Tabs[0].Type != plugin.PanelDashboard {
		t.Fatalf("overview should render a dashboard: %+v", byKind["overview"].Detail.Tabs)
	}
	for _, kind := range []string{"qemu", "lxc", "node", "storage", "task"} {
		if byKind[kind].Watch == nil || byKind[kind].Watch.RouteID != "proxmox.resource.watch" {
			t.Fatalf("%s resource watch = %+v", kind, byKind[kind].Watch)
		}
	}
	for _, tab := range byKind["qemu"].Detail.Tabs {
		if tab.Key == "summary" {
			cfg := tab.Config.(plugin.ObjectDetailConfig)
			if cfg.Watch == nil || cfg.Watch.RouteID != "proxmox.object.watch" {
				t.Fatalf("qemu summary watch = %+v", cfg.Watch)
			}
		}
	}
	for _, tab := range byKind["task"].Detail.Tabs {
		if tab.Key == "log" {
			cfg := tab.Config.(plugin.TableConfig)
			if cfg.Watch == nil || cfg.Watch.RouteID != "proxmox.task.log.watch" {
				t.Fatalf("task log watch = %+v", cfg.Watch)
			}
		}
	}
	for _, state := range []string{"running", "ok", "warning", "failed", "critical"} {
		if statusSeverities[state] == "" {
			t.Fatalf("missing status severity for %q", state)
		}
	}
}

func TestOverviewAndHealthRoutes(t *testing.T) {
	srv := fakeProxmox(t)
	defer srv.Close()

	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	frame, err := overviewFrame(context.Background(), sess)
	if err != nil {
		t.Fatalf("overview frame: %v", err)
	}
	if frame["nodes"] != 1 || frame["guests"] != 3 || frame["runningGuests"] != int64(1) {
		t.Fatalf("overview frame = %+v", frame)
	}
	if frame["failedTasks"] != int64(1) {
		t.Fatalf("failed task count = %+v", frame["failedTasks"])
	}

	rows, err := healthRows(context.Background(), sess)
	if err != nil {
		t.Fatalf("health rows: %v", err)
	}
	foundFailedTask := false
	for _, row := range rows {
		if row["title"] == "Recent task failed" {
			foundFailedTask = true
		}
	}
	if !foundFailedTask {
		t.Fatalf("health rows missing failed task finding: %+v", rows)
	}
}

func hasUsageField(cfg plugin.ObjectDetailConfig, key string) bool {
	for _, section := range cfg.Sections {
		for _, field := range section.Fields {
			if field.Key == key && field.Usage != nil {
				return true
			}
		}
	}
	return false
}

func TestGuestStoragePickerUsesContentContext(t *testing.T) {
	qemu := cloneSchema("qemu")
	lxc := cloneSchema("lxc")
	if got := schemaField(t, qemu, "storage").OptionsSource.Params["content"]; got != "images" {
		t.Fatalf("qemu clone storage content = %q", got)
	}
	if got := schemaField(t, lxc, "storage").OptionsSource.Params["content"]; got != "rootdir" {
		t.Fatalf("lxc clone storage content = %q", got)
	}
	restore := restoreSchema("qemu")
	archive := schemaField(t, restore, "archive")
	if archive.Default != "${resource.uid}" {
		t.Fatalf("restore archive default = %#v", archive.Default)
	}
}

func schemaField(t *testing.T, schema *plugin.Schema, key string) plugin.Field {
	t.Helper()
	for _, group := range schema.Groups {
		for _, field := range group.Fields {
			if field.Key == key {
				return field
			}
		}
	}
	t.Fatalf("field %q missing", key)
	return plugin.Field{}
}

// --- helpers --------------------------------------------------------------

// fakeProxmox serves the shared fake cluster, plus an offline storage whose
// content request fails the way PVE's does: a 500 whose reason phrase carries
// the activation failure.
func fakeProxmox(t *testing.T) *httptest.Server {
	t.Helper()
	fake := pvefake.New()
	fake.Handle("GET /nodes/pve/storage/nvme-storage/content", func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = fmt.Fprint(conn, "HTTP/1.1 500 could not activate storage 'nvme-storage', zfs error: cannot import 'nvme-storage': no such pool available\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
	})
	return httptest.NewTLSServer(fake)
}

func dialSession(t *testing.T, host, port string) *Session {
	t.Helper()
	cfg := plugin.ConnectConfig{
		Net: directNet{},
		Config: map[string]any{
			"host": host, "port": atoi(port), "verify_tls": false,
			"auth": "token", "token_id": "root@pam!test", "token_secret": "secret",
		},
	}
	s, err := connect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	return s.(*Session)
}

func callList(t *testing.T, sess *Session, h plugin.Handler, params map[string]string) plugin.Page[plugin.TableRow] {
	t.Helper()
	result, err := h(newRC(sess, params))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	page, ok := result.(plugin.Page[plugin.TableRow])
	if !ok {
		t.Fatalf("unexpected result type %T", result)
	}
	return page
}

func newRC(sess *Session, params map[string]string) *plugin.RequestContext {
	return plugin.NewRequestContext(context.Background(), plugin.User{}, sess, params, url.Values{}, nil)
}

// directNet dials the literal address — the fake server runs on the configured
// host:port, so the same transport the gateway wires is exercised end to end.
type directNet struct{}

func (directNet) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}

func (directNet) HTTP() (string, http.RoundTripper, bool) { return "", nil, false }

func splitHostPort(t *testing.T, raw string) (host, port string) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	host, port, err = net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatalf("split host: %v", err)
	}
	return host, port
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func TestIrreversibleActionsAskForTheTypedName(t *testing.T) {
	routes := map[string]plugin.Route{}
	for _, r := range Routes() {
		routes[r.ID] = r
	}
	actions := map[string]plugin.ProjectedAction{}
	for _, a := range plugin.BuildProjection(New().Manifest(), routes).Actions {
		actions[a.ID] = a
	}
	for _, id := range []string{"act.qemu.snapshot.rollback", "act.lxc.snapshot.rollback", "act.node.power", "act.qemu.destroy", "act.lxc.destroy"} {
		if !plugin.NeedsTypedConfirm(actions[id], nil) {
			t.Errorf("%s must ask the user to type the target", id)
		}
	}
	for _, id := range []string{"act.qemu.shutdown", "act.qemu.snapshot.delete", "act.task.stop"} {
		if plugin.NeedsTypedConfirm(actions[id], nil) {
			t.Errorf("%s is recoverable or bulk and should not need typing", id)
		}
	}
	for _, kind := range []string{"qemu", "lxc"} {
		restore := actions["act."+kind+".backup.restore"]
		if restore.Risk != plugin.RiskDestructive {
			t.Errorf("%s restore risk = %q, want destructive: it can replace a guest", kind, restore.Risk)
		}
		if plugin.NeedsTypedConfirm(restore, map[string]any{"vmid": 300, "archive": "a"}) {
			t.Errorf("%s restore to a new VMID should not need typing", kind)
		}
		if !plugin.NeedsTypedConfirm(restore, map[string]any{"vmid": 100, "archive": "a", "force": true}) {
			t.Errorf("%s restore over an existing guest must ask for its VMID", kind)
		}
		if restore.ConfirmPhrase != "${input.vmid}" {
			t.Errorf("%s restore phrase = %q, want the VMID being overwritten", kind, restore.ConfirmPhrase)
		}
	}
}

func TestRestoreOverAGuestIsConfirmedWithItsVMID(t *testing.T) {
	routes := map[string]plugin.Route{}
	for _, r := range Routes() {
		routes[r.ID] = r
	}
	for _, kind := range []string{"qemu", "lxc"} {
		route := routes["proxmox."+kind+".restore"]
		archive := "local:backup/vzdump-" + kind + "-100.vma.zst"
		over, err := route.ConfirmationFor(plugin.ConfirmRequest{
			Params: map[string]string{"node": "pve"},
			Input:  map[string]any{"vmid": "100", "archive": archive, "force": true},
		})
		if err != nil || !over.Required || over.Expected != "100" {
			t.Errorf("%s restore over 100 = %+v, %v; want the VMID 100 typed, not the node", kind, over, err)
		}
		fresh, err := route.ConfirmationFor(plugin.ConfirmRequest{
			Params: map[string]string{"node": "pve"},
			Input:  map[string]any{"vmid": "101", "archive": archive},
		})
		if err != nil || fresh.Required {
			t.Errorf("%s restore to a free VMID = %+v, %v; want no confirmation", kind, fresh, err)
		}
	}
}

func TestRestoreNamesTheGuestItWouldReplace(t *testing.T) {
	srv := httptest.NewTLSServer(pvefake.New())
	defer srv.Close()
	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	routes := map[string]plugin.Route{}
	for _, r := range Routes() {
		routes[r.ID] = r
	}
	want := map[string][]string{
		"qemu": {"100=VM 100 (web)", "101=101 (next free VMID)", "9000=VM 9000 (debian-template)"},
		"lxc":  {"101=101 (next free VMID)", "200=CT 200 (ct1)"},
	}
	for kind, options := range want {
		for _, a := range New().Manifest().Actions {
			if a.ID == "act."+kind+".backup.restore" && a.Target != "${option.vmid}" {
				t.Errorf("%s restore target = %q, want the guest the VMID names", kind, a.Target)
			}
		}
		vmid := schemaField(t, restoreSchema(kind), "vmid")
		if vmid.Label != "Target VMID" || vmid.OptionsSource == nil {
			t.Fatalf("%s restore vmid = %+v, want a Target VMID suggesting the node's guests", kind, vmid)
		}
		route, ok := routes[vmid.OptionsSource.RouteID]
		if !ok {
			t.Fatalf("%s restore vmid options route %q is not registered", kind, vmid.OptionsSource.RouteID)
		}
		var got []string
		for _, row := range callList(t, sess, route.Handle, map[string]string{"node": "pve"}).Items {
			got = append(got, fmt.Sprint(row["value"], "=", row["label"]))
		}
		if fmt.Sprint(got) != fmt.Sprint(options) {
			t.Errorf("%s guest options = %v, want %v", kind, got, options)
		}
	}
}

func TestARefusedNextIDCostsOneReloginPerSession(t *testing.T) {
	var mu sync.Mutex
	logins, nextids := 0, 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api2/json/access/ticket", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		logins++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"ticket":"t","CSRFPreventionToken":"csrf"}}`))
	})
	mux.HandleFunc("/api2/json/version", pvefake.JSON(`{"data":{"version":"8.1.0","release":"8"}}`))
	mux.HandleFunc("/api2/json/cluster/nextid", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		nextids++
		mu.Unlock()
		w.WriteHeader(http.StatusForbidden)
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	host, port := splitHostPort(t, srv.URL)
	sp, err := connect(context.Background(), plugin.ConnectConfig{
		Net: directNet{},
		Config: map[string]any{
			"host": host, "port": atoi(port), "verify_tls": false,
			"auth": "password", "username": "audit@pve", "password": "secret",
		},
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	sess := sp.(*Session)
	mu.Lock()
	before := logins
	mu.Unlock()
	for range 5 {
		if id := sess.nextVMID(context.Background()); id != "" {
			t.Fatalf("nextVMID = %q, want no suggestion when refused", id)
		}
	}
	mu.Lock()
	if logins-before != 1 || nextids != 2 {
		t.Fatalf("5 suggestions cost %d re-logins and %d nextid calls, want 1 and 2 (the refusal and its retry)", logins-before, nextids)
	}
	mu.Unlock()

	sess.nextIDRefusedAt.Store(time.Now().Add(-nextIDRetry - time.Second).UnixNano())
	_ = sess.nextVMID(context.Background())
	mu.Lock()
	defer mu.Unlock()
	if nextids != 4 {
		t.Fatalf("after %v nextid was called %d times in all, want it asked again (4)", nextIDRetry, nextids)
	}
}

func TestInventoryListsNameAndReferenceEachRow(t *testing.T) {
	fake := pvefake.New()
	fake.Handle("GET /cluster/ha/resources", pvefake.JSON(`{"data":[{"sid":"vm:100","type":"vm","state":"started"}]}`))
	fake.Handle("GET /pools", pvefake.JSON(`{"data":[{"poolid":"prod","members":[{"id":"qemu/100"},{"id":"lxc/200"}]}]}`))
	fake.Handle("GET /cluster/replication", pvefake.JSON(`{"data":[{"guest":"100-0","last_sync":1767323045}]}`))
	srv := httptest.NewTLSServer(fake)
	defer srv.Close()
	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	cases := []struct {
		list  func(*plugin.RequestContext) (any, error)
		kind  string
		name  string
		extra string
		want  any
	}{
		{listHAResources, "ha", "vm:100", "type", "vm"},
		{listPools, "pool", "prod", "members", 2},
		{listReplication, "replication", "100-0", "last_sync", "2026-01-02T03:04:05Z"},
	}
	for _, tc := range cases {
		res, err := tc.list(newRC(sess, nil))
		if err != nil {
			t.Fatalf("%s: %v", tc.kind, err)
		}
		rows := res.(plugin.Page[plugin.TableRow]).Items
		if len(rows) != 1 || rows[0]["name"] != tc.name || rows[0][tc.extra] != tc.want {
			t.Fatalf("%s rows = %+v", tc.kind, rows)
		}
		if ref, ok := plugin.RefOf(rows[0]); !ok || ref != (plugin.ResourceIdentity{Kind: tc.kind, Name: tc.name, UID: tc.name}) {
			t.Fatalf("%s ref = %+v (%v)", tc.kind, ref, ok)
		}
	}
}
