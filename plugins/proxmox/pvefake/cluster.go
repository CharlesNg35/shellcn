package pvefake

import (
	"net/http"
	"time"
)

const (
	gib  = int64(1) << 30
	node = "pve"
)

// guest is one VM or container of the default cluster.
type guest struct {
	kind, name, status string
	vmid               int
	template           bool
	cpus               int
	mem, maxmem        int64
	config             map[string]any
	snapshots          []map[string]any
}

func (g guest) running() bool { return g.status == "running" }

var guests = []guest{
	{
		kind: "qemu", vmid: 100, name: "web", status: "running", cpus: 2, mem: 1 * gib, maxmem: 2 * gib,
		config: map[string]any{"name": "web", "memory": 2048, "balloon": 512, "cores": 2, "sockets": 1, "ostype": "l26", "tags": "prod"},
		snapshots: []map[string]any{
			{"name": "pre-upgrade", "description": "before update", "snaptime": 1700000000, "vmstate": 1},
		},
	},
	{
		kind: "qemu", vmid: 9000, name: "debian-template", status: "stopped", template: true, cpus: 2, maxmem: 2 * gib,
		config: map[string]any{"name": "debian-template", "memory": 2048, "cores": 2, "sockets": 1, "ostype": "l26", "template": 1},
	},
	{
		kind: "lxc", vmid: 200, name: "ct1", status: "stopped", cpus: 1, maxmem: gib / 2,
		config: map[string]any{"hostname": "ct1", "memory": 512, "cores": 1, "ostype": "debian"},
	},
}

func findGuest(kind, vmid string) (guest, bool) {
	for _, g := range guests {
		if g.kind == kind && itoa(g.vmid) == vmid {
			return g, true
		}
	}
	return guest{}, false
}

// Guest CPU, network and disk follow these waves; the node adds its own load.
var (
	cpuWave   = [3]float64{0.25, 0.12, 600}
	netInWave = [3]float64{48_000, 30_000, 900}
	netOut    = [3]float64{12_000, 8_000, 420}
	diskRead  = [3]float64{220_000, 180_000, 1200}
	diskWrite = [3]float64{90_000, 60_000, 780}
)

func at(t time.Time, w [3]float64) float64 {
	return wave(t, w[0], w[1], time.Duration(w[2])*time.Second)
}

// total is what a counter of wave w has summed since the guest booted.
func total(t time.Time, w [3]float64) int64 {
	p := time.Duration(w[2]) * time.Second
	boot := time.Unix(t.Unix()-uptime(t), 0)
	return counter(t, w[0], w[1], p) - counter(boot, w[0], w[1], p)
}

func (s *Server) routes() {
	h := func(pattern string, fn http.HandlerFunc) { s.defaults.HandleFunc(prefixed(pattern), fn) }

	h("GET /version", JSON(`{"data":{"version":"8.1.0","release":"8","repoid":"fake"}}`))
	h("POST /access/ticket", JSON(`{"data":{"ticket":"`+authTicket+`","CSRFPreventionToken":"fake-csrf","username":"root@pam"}}`))
	h("GET /cluster/resources", s.clusterResources)
	h("GET /cluster/nextid", func(w http.ResponseWriter, _ *http.Request) { Write(w, itoa(nextID())) })
	h("GET /cluster/tasks", func(w http.ResponseWriter, _ *http.Request) { Write(w, s.tasks()) })
	h("GET /nodes", s.nodes)
	h("GET /nodes/{node}/status", s.nodeStatus)
	h("GET /nodes/{node}/rrddata", s.nodeRRD)
	h("GET /nodes/{node}/storage", JSON(`{"data":[
		{"storage":"local","type":"dir","content":"backup,iso,vztmpl","used":10737418240,"total":107374182400,"avail":96636764160,"active":1,"enabled":1,"shared":0},
		{"storage":"local-lvm","type":"lvmthin","content":"images,rootdir","used":42949672960,"total":214748364800,"avail":171798691840,"active":1,"enabled":1,"shared":0}]}`))
	h("GET /nodes/{node}/storage/local/content", JSON(`{"data":[{"volid":"local:backup/vzdump-qemu-100-2026_07_01-00_00_00.vma.zst","content":"backup","format":"vma.zst","size":1048576,"vmid":"100","ctime":1700000000}]}`))
	h("GET /nodes/{node}/tasks", func(w http.ResponseWriter, _ *http.Request) { Write(w, s.tasks()) })
	h("GET /nodes/{node}/tasks/{upid}/status", JSON(`{"data":{"status":"stopped","exitstatus":"OK","type":"qmclone","upid":"x"}}`))
	h("GET /nodes/{node}/tasks/{upid}/log", JSON(`{"data":[{"n":1,"t":"starting"},{"n":2,"t":"done"}]}`))
	h("DELETE /nodes/{node}/tasks/{upid}", func(w http.ResponseWriter, _ *http.Request) { Write(w, nil) })
	h("GET /nodes/{node}/syslog", JSON(`{"data":[{"n":1,"t":"Dec 13 08:00:01 pve systemd[1]: Started pvestatd.service."}]}`))
	h("GET /nodes/{node}/{kind}/{vmid}/status/current", s.guestStatus)
	h("GET /nodes/{node}/{kind}/{vmid}/config", s.guestConfig)
	h("GET /nodes/{node}/{kind}/{vmid}/snapshot", s.guestSnapshots)
	h("GET /nodes/{node}/{kind}/{vmid}/rrddata", s.guestRRD)
	h("POST /nodes/{node}/qemu/{vmid}/vncproxy", s.vncProxy)
	h("GET /nodes/{node}/qemu/{vmid}/vncwebsocket", s.vncWebsocket)
	s.termRoutes(h)
}

// nextID is the lowest free VMID from 100, as PVE answers /cluster/nextid.
func nextID() int {
	used := map[int]bool{}
	for _, g := range guests {
		used[g.vmid] = true
	}
	id := 100
	for used[id] {
		id++
	}
	return id
}

func (s *Server) clusterResources(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("type") == "storage" {
		Write(w, []map[string]any{{"type": "storage", "id": "storage/pve/local", "storage": "local", "node": node, "plugintype": "dir", "content": "backup,iso,vztmpl", "disk": 10737418240, "maxdisk": 107374182400, "status": "available"}})
		return
	}
	now := s.now()
	rows := make([]map[string]any, 0, len(guests))
	for _, g := range guests {
		row := map[string]any{
			"type": g.kind, "id": g.kind + "/" + itoa(g.vmid), "vmid": g.vmid, "name": g.name, "node": node,
			"status": g.status, "maxmem": g.maxmem, "maxcpu": g.cpus, "cpu": 0, "mem": 0,
		}
		if g.template {
			row["template"] = 1
		}
		if g.running() {
			row["cpu"], row["mem"], row["uptime"] = at(now, cpuWave), g.mem, uptime(now)
		}
		rows = append(rows, row)
	}
	Write(w, rows)
}

func (s *Server) nodes(w http.ResponseWriter, _ *http.Request) {
	now := s.now()
	Write(w, []map[string]any{{
		"node": node, "status": "online", "cpu": s.nodeCPU(now), "maxcpu": 4,
		"mem": s.nodeMem(now), "maxmem": 4 * gib, "uptime": 7200 + uptime(now),
	}})
}

func (s *Server) nodeCPU(t time.Time) float64 { return wave(t, 0.18, 0.08, 7*time.Minute) }

func (s *Server) nodeMem(t time.Time) int64 {
	return int64(wave(t, 1.6, 0.2, 20*time.Minute) * float64(gib))
}

func (s *Server) nodeStatus(w http.ResponseWriter, _ *http.Request) {
	now := s.now()
	Write(w, map[string]any{
		"cpu":        s.nodeCPU(now),
		"cpuinfo":    map[string]any{"cpus": 4, "cores": 4, "sockets": 1, "model": "Fake CPU @ 3.00GHz"},
		"memory":     map[string]any{"used": s.nodeMem(now), "total": 4 * gib, "free": 4*gib - s.nodeMem(now)},
		"rootfs":     map[string]any{"used": 10737418240, "total": 107374182400},
		"uptime":     7200 + uptime(now),
		"loadavg":    []string{"0.42", "0.38", "0.30"},
		"pveversion": "pve-manager/8.1.0/fake",
		"kversion":   "Linux 6.8.12-fake-pve",
	})
}

func (s *Server) guestStatus(w http.ResponseWriter, r *http.Request) {
	g, ok := findGuest(r.PathValue("kind"), r.PathValue("vmid"))
	if !ok {
		http.Error(w, `{"data":null}`, http.StatusInternalServerError)
		return
	}
	row := map[string]any{"status": g.status, "name": g.name, "vmid": g.vmid, "cpus": g.cpus, "maxmem": g.maxmem, "cpu": 0, "mem": 0, "uptime": 0}
	if g.template {
		row["template"] = 1
	}
	if g.running() {
		now := s.now()
		row["cpu"], row["mem"], row["uptime"] = at(now, cpuWave), g.mem, uptime(now)
		row["netin"], row["netout"] = total(now, netInWave), total(now, netOut)
		row["diskread"], row["diskwrite"] = total(now, diskRead), total(now, diskWrite)
	}
	Write(w, row)
}

func (s *Server) guestConfig(w http.ResponseWriter, r *http.Request) {
	g, _ := findGuest(r.PathValue("kind"), r.PathValue("vmid"))
	Write(w, g.config)
}

func (s *Server) guestSnapshots(w http.ResponseWriter, r *http.Request) {
	g, _ := findGuest(r.PathValue("kind"), r.PathValue("vmid"))
	rows := append([]map[string]any{}, g.snapshots...)
	current := map[string]any{"name": "current", "description": "You are here!", "running": 0}
	if g.running() {
		current["running"] = 1
	}
	if n := len(g.snapshots); n > 0 {
		current["parent"] = g.snapshots[n-1]["name"]
	}
	Write(w, append(rows, current))
}

// uptime counts from a fixed epoch so a frozen clock gives a fixed value.
func uptime(t time.Time) int64 { return 3600 + t.Unix()%86400 }

func (s *Server) tasks() []map[string]any {
	now := s.now()
	started := now.Add(-time.Hour).Unix()
	return []map[string]any{
		{"upid": "UPID:pve:00001234:0AB12345:65000000:vzdump:100:root@pam:", "node": node, "type": "vzdump", "id": "100", "user": "root@pam", "starttime": started, "endtime": now.Add(-55 * time.Minute).Unix(), "status": "stopped", "exitstatus": "ERROR"},
		{"upid": "UPID:pve:00001235:0AB12345:65000010:qmstart:100:root@pam:", "node": node, "type": "qmstart", "id": "100", "user": "root@pam", "starttime": started, "status": "running"},
	}
}
