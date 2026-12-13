// Package hostmonitor collects operating-system inventory and metrics for the
// server monitor plugin and the agent's remote host-monitor mode.
package hostmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
	"github.com/shirou/gopsutil/v4/sensors"
)

type Row map[string]any

type Backend interface {
	Overview(context.Context) (map[string]any, error)
	Metrics(context.Context) (map[string]any, error)
	MetricsHistory(context.Context) ([]map[string]any, error)
	Processes(context.Context) ([]Row, error)
	Services(context.Context) ([]Row, error)
	Disks(context.Context) ([]Row, error)
	DiskIO(context.Context) ([]Row, error)
	Networks(context.Context) ([]Row, error)
	Connections(context.Context) ([]Row, error)
	Users(context.Context) ([]Row, error)
	Sensors(context.Context) ([]Row, error)
	CPUInfo(context.Context) ([]Row, error)
	Drives(context.Context) ([]Row, error)
}

type Options struct {
	ProcessLimit    int
	ConnectionLimit int
	// History, when set, is served as the host's recent metrics.
	History *History
	// ReadOnly refuses every Controller call: the agent only observes.
	ReadOnly bool
	// Version is the agent's build version, reported in the overview.
	Version string
}

type Local struct {
	opts      Options
	diskRates *counterRates
	netRates  *counterRates
}

func NewLocal(opts Options) *Local {
	if opts.ProcessLimit <= 0 {
		opts.ProcessLimit = 1000
	}
	if opts.ConnectionLimit <= 0 {
		opts.ConnectionLimit = 1000
	}
	return &Local{opts: opts, diskRates: newCounterRates(), netRates: newCounterRates()}
}

func (l *Local) Overview(ctx context.Context) (map[string]any, error) {
	out := map[string]any{
		"os":           runtime.GOOS,
		"kernelArch":   runtime.GOARCH,
		"agentVersion": l.opts.Version,
		"readOnly":     l.opts.ReadOnly,
	}
	if info, err := host.InfoWithContext(ctx); err == nil {
		out["hostname"] = info.Hostname
		out["os"] = info.OS
		out["platform"] = info.Platform
		out["platformFamily"] = info.PlatformFamily
		out["platformVersion"] = info.PlatformVersion
		out["kernelVersion"] = info.KernelVersion
		out["kernelArch"] = info.KernelArch
		out["uptimeSeconds"] = info.Uptime
		out["bootTime"] = unixSeconds(info.BootTime)
		out["virtualizationSystem"] = info.VirtualizationSystem
		out["virtualizationRole"] = info.VirtualizationRole
	}
	if infos, err := cpu.InfoWithContext(ctx); err == nil {
		out["cpuCores"] = len(infos)
		if len(infos) > 0 {
			out["cpuModel"] = infos[0].ModelName
			out["cpuMhz"] = infos[0].Mhz
			out["cpuVendor"] = infos[0].VendorID
			out["cpuFamily"] = infos[0].Family
			out["cpuStepping"] = infos[0].Stepping
		}
	}
	if pct, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(pct) > 0 {
		out["cpuPct"] = pct[0]
	}
	if pct, err := cpu.PercentWithContext(ctx, 0, true); err == nil {
		out["cpuPerCore"] = pct
	}
	if avg, err := load.AvgWithContext(ctx); err == nil {
		out["load1"] = avg.Load1
		out["load5"] = avg.Load5
		out["load15"] = avg.Load15
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		out["memTotal"] = vm.Total
		out["memAvailable"] = vm.Available
		out["memUsed"] = vm.Used
		out["memPct"] = vm.UsedPercent
	}
	if sm, err := mem.SwapMemoryWithContext(ctx); err == nil {
		out["swapTotal"] = sm.Total
		out["swapUsed"] = sm.Used
		out["swapPct"] = sm.UsedPercent
	}
	if pids, err := process.PidsWithContext(ctx); err == nil {
		out["processes"] = len(pids)
	}
	if users, err := host.UsersWithContext(ctx); err == nil {
		out["sessions"] = len(users)
	}
	return out, nil
}

func (l *Local) Metrics(ctx context.Context) (map[string]any, error) {
	out := l.sample(ctx, true)
	out["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
	return out, nil
}

// MetricsHistory returns the recorded recent frames, oldest first; none when
// no recorder runs.
func (l *Local) MetricsHistory(context.Context) ([]map[string]any, error) {
	if l.opts.History == nil {
		return nil, nil
	}
	return l.opts.History.Frames(), nil
}

func (l *Local) sample(ctx context.Context, withCPU bool) map[string]any {
	out := map[string]any{}
	if withCPU {
		if pct, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(pct) > 0 {
			out["cpuPct"] = pct[0]
		}
	}
	if avg, err := load.AvgWithContext(ctx); err == nil {
		out["load1"] = avg.Load1
		out["load5"] = avg.Load5
		out["load15"] = avg.Load15
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		out["memPct"] = vm.UsedPercent
		out["memUsed"] = vm.Used
		out["memTotal"] = vm.Total
	}
	if sm, err := mem.SwapMemoryWithContext(ctx); err == nil {
		out["swapPct"] = sm.UsedPercent
		out["swapUsed"] = sm.Used
		out["swapTotal"] = sm.Total
	}
	if ios, err := gnet.IOCountersWithContext(ctx, false); err == nil && len(ios) > 0 {
		out["netBytesRecv"] = ios[0].BytesRecv
		out["netBytesSent"] = ios[0].BytesSent
	}
	if ios, err := disk.IOCountersWithContext(ctx); err == nil {
		var read, written uint64
		for _, io := range ios {
			read += io.ReadBytes
			written += io.WriteBytes
		}
		out["diskReadBytes"] = read
		out["diskWriteBytes"] = written
	}
	// The count comes from the pid list rather than from constructing a process
	// object per pid: this runs on every metrics tick, for every connection.
	if pids, err := process.PidsWithContext(ctx); err == nil {
		out["processes"] = len(pids)
	}
	if users, err := host.UsersWithContext(ctx); err == nil {
		out["sessions"] = len(users)
	}
	return out
}

// Processes returns the host's processes, heaviest first, capped at ProcessLimit.
// Ranking needs memory for every process, but the remaining per-process reads
// (each its own /proc lookup) are issued only for those that survive the cap.
func (l *Local) Processes(ctx context.Context) ([]Row, error) {
	procs, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return []Row{}, nil
	}
	type ranked struct {
		proc *process.Process
		rss  uint64
		vms  uint64
	}
	ranking := make([]ranked, 0, len(procs))
	for _, p := range procs {
		entry := ranked{proc: p}
		if mi, err := p.MemoryInfoWithContext(ctx); err == nil && mi != nil {
			entry.rss, entry.vms = mi.RSS, mi.VMS
		}
		ranking = append(ranking, entry)
	}
	sort.Slice(ranking, func(i, j int) bool { return ranking[i].rss > ranking[j].rss })
	if l.opts.ProcessLimit > 0 && len(ranking) > l.opts.ProcessLimit {
		ranking = ranking[:l.opts.ProcessLimit]
	}
	rows := make([]Row, 0, len(ranking))
	for _, entry := range ranking {
		p := entry.proc
		name, _ := p.NameWithContext(ctx)
		status, _ := p.StatusWithContext(ctx)
		user, _ := p.UsernameWithContext(ctx)
		cmdline, _ := p.CmdlineWithContext(ctx)
		created, _ := p.CreateTimeWithContext(ctx)
		threads, _ := p.NumThreadsWithContext(ctx)
		ppid, _ := p.PpidWithContext(ctx)
		nice, _ := p.NiceWithContext(ctx)
		memPct, _ := p.MemoryPercentWithContext(ctx)
		cpuPct, _ := p.CPUPercentWithContext(ctx)
		rows = append(rows, Row{
			"_id":  strconv.Itoa(int(p.Pid)),
			"pid":  p.Pid,
			"ppid": ppid,
			"nice": nice,
			// Without a start time a reused PID cannot be told apart, so
			// the process is not offered for signals.
			"controllable": !l.opts.ReadOnly && created > 0,
			"name":         name,
			"status":       strings.Join(status, ","),
			"user":         user,
			"cpuPct":       cpuPct,
			"memPct":       memPct,
			"rss":          entry.rss,
			"vms":          entry.vms,
			"threads":      threads,
			"createdAt":    unixMillis(created),
			"cmdline":      cmdline,
		})
	}
	return rows, nil
}

func (l *Local) Services(ctx context.Context) ([]Row, error) {
	switch runtime.GOOS {
	case "linux":
		return l.linuxServices(ctx)
	case "darwin":
		return darwinServices(ctx)
	case "windows":
		return windowsServices(ctx)
	default:
		return []Row{}, nil
	}
}

func (l *Local) linuxServices(ctx context.Context) ([]Row, error) {
	path, err := exec.LookPath("systemctl")
	if err != nil {
		return []Row{}, nil
	}
	cmd := exec.CommandContext(ctx, path, "list-units", "--type=service", "--all", "--no-legend", "--no-pager", "--plain")
	out, err := cmd.Output()
	if err != nil {
		return []Row{}, nil
	}
	startup := unitFileStates(ctx, path)
	lines := strings.Split(string(out), "\n")
	rows := make([]Row, 0, len(lines))
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		rows = append(rows, Row{
			"_id":          fields[0],
			"unit":         fields[0],
			"name":         strings.TrimSuffix(fields[0], ".service"),
			"load":         fields[1],
			"active":       fields[2],
			"sub":          fields[3],
			"description":  desc,
			"startup":      startup[fields[0]],
			"controllable": !l.opts.ReadOnly,
		})
	}
	return rows, nil
}

// unitFileStates maps each service unit to its unit-file state (enabled,
// disabled, static, masked…), which list-units does not report.
func unitFileStates(ctx context.Context, systemctl string) map[string]string {
	out, err := exec.CommandContext(ctx, systemctl, "list-unit-files", "--type=service", "--no-legend", "--no-pager", "--plain").Output()
	states := map[string]string{}
	if err != nil {
		return states
	}
	for _, line := range strings.Split(string(out), "\n") {
		if fields := strings.Fields(line); len(fields) >= 2 {
			states[fields[0]] = fields[1]
		}
	}
	return states
}

func darwinServices(ctx context.Context) ([]Row, error) {
	path, err := exec.LookPath("launchctl")
	if err != nil {
		return []Row{}, nil
	}
	out, err := exec.CommandContext(ctx, path, "list").Output()
	if err != nil {
		return []Row{}, nil
	}
	var rows []Row
	for i, line := range strings.Split(string(out), "\n") {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		active := "stopped"
		if fields[0] != "-" {
			active = "running"
		}
		rows = append(rows, Row{
			"_id":         fields[2],
			"unit":        fields[2],
			"name":        fields[2],
			"load":        "loaded",
			"active":      active,
			"sub":         fields[1],
			"description": fields[2],
		})
	}
	return rows, nil
}

func windowsServices(ctx context.Context) ([]Row, error) {
	path, err := exec.LookPath("sc.exe")
	if err != nil {
		return []Row{}, nil
	}
	out, err := exec.CommandContext(ctx, path, "query", "state=", "all").Output()
	if err != nil {
		return []Row{}, nil
	}
	var rows []Row
	var cur Row
	flush := func() {
		if len(cur) > 0 {
			rows = append(rows, cur)
		}
		cur = nil
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if name, ok := strings.CutPrefix(line, "SERVICE_NAME:"); ok {
			flush()
			name = strings.TrimSpace(name)
			cur = Row{"_id": name, "unit": name, "name": name, "load": "loaded"}
			continue
		}
		if cur == nil {
			continue
		}
		if display, ok := strings.CutPrefix(line, "DISPLAY_NAME:"); ok {
			cur["description"] = strings.TrimSpace(display)
			continue
		}
		if state, ok := strings.CutPrefix(line, "STATE"); ok {
			_, state, _ = strings.Cut(state, ":")
			fields := strings.Fields(state)
			if len(fields) > 1 {
				cur["active"] = strings.ToLower(fields[1])
				cur["sub"] = strings.Join(fields[1:], " ")
			}
		}
	}
	flush()
	return rows, nil
}

func (l *Local) Disks(ctx context.Context) ([]Row, error) {
	parts, err := disk.PartitionsWithContext(ctx, false)
	if err == nil && len(parts) == 0 {
		parts, err = containerFilesystems(ctx)
	}
	if err != nil {
		return []Row{}, nil
	}
	rows := make([]Row, 0, len(parts))
	for _, part := range parts {
		row := Row{
			"_id":        part.Mountpoint,
			"device":     part.Device,
			"mountpoint": part.Mountpoint,
			"fstype":     part.Fstype,
			"opts":       strings.Join(part.Opts, ","),
		}
		if usage, err := disk.UsageWithContext(ctx, part.Mountpoint); err == nil {
			row["total"] = usage.Total
			row["used"] = usage.Used
			row["free"] = usage.Free
			row["usedPct"] = usage.UsedPercent
			row["inodesTotal"] = usage.InodesTotal
			row["inodesUsed"] = usage.InodesUsed
			row["inodesUsedPct"] = usage.InodesUsedPercent
			if usage.Total > 0 {
				row["status"] = usageStatus(max(usage.UsedPercent, usage.InodesUsedPercent))
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// DiskIO reports each block device's cumulative counters and its current
// throughput, IOPS and busy time.
func (l *Local) DiskIO(ctx context.Context) ([]Row, error) {
	totals, rates, err := l.diskRates.measure(ctx, readDiskCounters)
	if err != nil {
		return []Row{}, nil
	}
	rows := make([]Row, 0, len(totals))
	for name, c := range totals {
		r := rates[name]
		row := Row{
			"_id":        name,
			"name":       name,
			"readCount":  c["readCount"],
			"writeCount": c["writeCount"],
			"readBytes":  c["readBytes"],
			"writeBytes": c["writeBytes"],
			"readTime":   float64(c["readTime"]) / 1000,
			"writeTime":  float64(c["writeTime"]) / 1000,
			"ioTime":     float64(c["ioTime"]) / 1000,
		}
		if r != nil {
			row["readRate"] = r["readBytes"]
			row["writeRate"] = r["writeBytes"]
			row["readIops"] = r["readCount"]
			row["writeIops"] = r["writeCount"]
			// ioTime counts milliseconds the device was busy, so its rate per
			// second over 1000 ms is the share of time the device was busy.
			row["utilPct"] = min(r["ioTime"]/10, 100)
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return fmt.Sprint(rows[i]["name"]) < fmt.Sprint(rows[j]["name"]) })
	return rows, nil
}

func readDiskCounters(ctx context.Context) (map[string]map[string]uint64, error) {
	ios, err := disk.IOCountersWithContext(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]uint64, len(ios))
	for name, io := range ios {
		out[name] = map[string]uint64{
			"readCount": io.ReadCount, "writeCount": io.WriteCount,
			"readBytes": io.ReadBytes, "writeBytes": io.WriteBytes,
			"readTime": io.ReadTime, "writeTime": io.WriteTime, "ioTime": io.IoTime,
		}
	}
	return out, nil
}

// Networks reports each interface with its addresses, link state, cumulative
// counters and current receive/transmit rates.
func (l *Local) Networks(ctx context.Context) ([]Row, error) {
	ifaces, err := gnet.InterfacesWithContext(ctx)
	if err != nil {
		return []Row{}, nil
	}
	totals, rates, _ := l.netRates.measure(ctx, readNetCounters)
	rows := make([]Row, 0, len(ifaces))
	for _, iface := range ifaces {
		addrs := make([]string, 0, len(iface.Addrs))
		for _, addr := range iface.Addrs {
			addrs = append(addrs, addr.Addr)
		}
		c := totals[iface.Name]
		row := Row{
			"_id":         iface.Name,
			"name":        iface.Name,
			"state":       linkState(iface.Flags),
			"mtu":         iface.MTU,
			"hardware":    iface.HardwareAddr,
			"flags":       strings.Join(iface.Flags, ","),
			"addresses":   strings.Join(addrs, ", "),
			"bytesRecv":   c["bytesRecv"],
			"bytesSent":   c["bytesSent"],
			"packetsRecv": c["packetsRecv"],
			"packetsSent": c["packetsSent"],
			"errors":      c["errorsIn"] + c["errorsOut"],
			"drops":       c["dropsIn"] + c["dropsOut"],
		}
		if speed := linkSpeedMbps(iface.Name); speed > 0 {
			row["speedMbps"] = speed
			row["speed"] = speedLabel(speed)
		}
		if r := rates[iface.Name]; r != nil {
			row["recvRate"] = r["bytesRecv"]
			row["sentRate"] = r["bytesSent"]
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// speedLabel writes a link speed the way NICs are named: 100 Mb/s, 2.5 Gb/s.
func speedLabel(mbps float64) string {
	if mbps >= 1000 {
		return strconv.FormatFloat(mbps/1000, 'f', -1, 64) + " Gb/s"
	}
	return strconv.FormatFloat(mbps, 'f', -1, 64) + " Mb/s"
}

func readNetCounters(ctx context.Context) (map[string]map[string]uint64, error) {
	counters, err := gnet.IOCountersWithContext(ctx, true)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]uint64, len(counters))
	for _, c := range counters {
		out[c.Name] = map[string]uint64{
			"bytesRecv": c.BytesRecv, "bytesSent": c.BytesSent,
			"packetsRecv": c.PacketsRecv, "packetsSent": c.PacketsSent,
			"errorsIn": c.Errin, "errorsOut": c.Errout, "dropsIn": c.Dropin, "dropsOut": c.Dropout,
		}
	}
	return out, nil
}

func linkState(flags []string) string {
	for _, f := range flags {
		if f == "up" {
			return "up"
		}
	}
	return "down"
}

// linkSpeedMbps is the negotiated link speed, 0 when the interface reports
// none (virtual, wireless, down).
func linkSpeedMbps(name string) float64 {
	if runtime.GOOS != "linux" {
		return 0
	}
	b, err := os.ReadFile(filepath.Join(sysRoot(), "class", "net", name, "speed"))
	if err != nil {
		return 0
	}
	mbps, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil || mbps <= 0 {
		return 0
	}
	return mbps
}

func (l *Local) Connections(ctx context.Context) ([]Row, error) {
	conns, err := gnet.ConnectionsWithContext(ctx, "inet")
	if err != nil {
		return []Row{}, nil
	}
	// A busy host holds far more sockets than the grid ever shows, so order and
	// cap the raw connections before turning them into rows.
	sort.Slice(conns, func(i, j int) bool {
		return endpoint(conns[i].Laddr.IP, conns[i].Laddr.Port) < endpoint(conns[j].Laddr.IP, conns[j].Laddr.Port)
	})
	if l.opts.ConnectionLimit > 0 && len(conns) > l.opts.ConnectionLimit {
		conns = conns[:l.opts.ConnectionLimit]
	}
	rows := make([]Row, 0, len(conns))
	for _, c := range conns {
		uid := fmt.Sprintf("%d:%s:%d:%s:%d:%s", c.Pid, c.Laddr.IP, c.Laddr.Port, c.Raddr.IP, c.Raddr.Port, c.Status)
		rows = append(rows, Row{
			"_id":        uid,
			"pid":        c.Pid,
			"family":     c.Family,
			"type":       c.Type,
			"localAddr":  endpoint(c.Laddr.IP, c.Laddr.Port),
			"remoteAddr": endpoint(c.Raddr.IP, c.Raddr.Port),
			"status":     strings.ToLower(c.Status),
			"uids":       joinInts(c.Uids),
		})
	}
	return rows, nil
}

func (l *Local) Users(ctx context.Context) ([]Row, error) {
	users, err := host.UsersWithContext(ctx)
	if err != nil {
		return []Row{}, nil
	}
	rows := make([]Row, 0, len(users))
	for _, u := range users {
		uid := strings.Join([]string{u.User, u.Terminal, u.Host, strconv.Itoa(u.Started)}, "|")
		rows = append(rows, Row{
			"_id":       uid,
			"user":      u.User,
			"terminal":  u.Terminal,
			"host":      u.Host,
			"startedAt": unixSeconds(uint64(u.Started)),
		})
	}
	return rows, nil
}

func (l *Local) Sensors(ctx context.Context) ([]Row, error) {
	temps, err := sensors.TemperaturesWithContext(ctx)
	if err != nil && len(temps) == 0 {
		return []Row{}, nil
	}
	rows := make([]Row, 0, len(temps))
	for _, t := range temps {
		uid := t.SensorKey
		if uid == "" {
			uid = strconv.FormatFloat(t.Temperature, 'f', 2, 64)
		}
		rows = append(rows, Row{
			"_id":         uid,
			"sensor":      t.SensorKey,
			"temperature": t.Temperature,
			"high":        t.High,
			"critical":    t.Critical,
			"status":      sensorStatus(t.Temperature, t.High, t.Critical),
		})
	}
	return rows, nil
}

// sensorStatus rates a reading against the limits its chip reports; a chip
// that reports none is "ok" at any temperature.
func sensorStatus(temp, high, critical float64) string {
	switch {
	case critical > 0 && temp >= critical:
		return "critical"
	case high > 0 && temp >= high:
		return "high"
	default:
		return "ok"
	}
}

// pseudoFilesystems hold no user data; they are left out of the list.
var pseudoFilesystems = map[string]bool{
	"proc": true, "sysfs": true, "devpts": true, "devtmpfs": true, "tmpfs": true, "cgroup": true, "cgroup2": true,
	"mqueue": true, "debugfs": true, "tracefs": true, "securityfs": true, "pstore": true, "bpf": true,
	"configfs": true, "fusectl": true, "hugetlbfs": true, "autofs": true, "binfmt_misc": true, "nsfs": true,
	"rpc_pipefs": true, "efivarfs": true, "ramfs": true, "squashfs": true,
}

// containerFilesystems lists a container's own filesystems (an overlay root,
// volumes), which the physical-device listing leaves out. Each device is shown
// once, at its shortest mount point, so bind-mounted files such as
// /etc/hosts don't each get a row.
func containerFilesystems(ctx context.Context) ([]disk.PartitionStat, error) {
	all, err := disk.PartitionsWithContext(ctx, true)
	if err != nil {
		return nil, err
	}
	byDevice := map[string]disk.PartitionStat{}
	for _, p := range all {
		if pseudoFilesystems[p.Fstype] || !isDir(p.Mountpoint) {
			continue
		}
		if cur, ok := byDevice[p.Device]; !ok || len(p.Mountpoint) < len(cur.Mountpoint) {
			byDevice[p.Device] = p
		}
	}
	out := make([]disk.PartitionStat, 0, len(byDevice))
	for _, p := range byDevice {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mountpoint < out[j].Mountpoint })
	return out, nil
}

// isDir is false for files bind-mounted into a container (/etc/hosts and
// the like), which share a filesystem the list already shows.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// usageStatus rates how full a filesystem is (space or inodes, whichever is
// fuller).
func usageStatus(pct float64) string {
	switch {
	case pct >= 95:
		return "critical"
	case pct >= 85:
		return "warn"
	default:
		return "ok"
	}
}

func (l *Local) CPUInfo(ctx context.Context) ([]Row, error) {
	infos, err := cpu.InfoWithContext(ctx)
	if err != nil {
		return []Row{}, nil
	}
	rows := make([]Row, 0, len(infos))
	for _, info := range infos {
		uid := strconv.Itoa(int(info.CPU))
		rows = append(rows, Row{
			"_id":       uid,
			"cpu":       info.CPU,
			"vendor":    info.VendorID,
			"family":    info.Family,
			"model":     info.Model,
			"modelName": info.ModelName,
			"stepping":  info.Stepping,
			"mhz":       info.Mhz,
			"cacheSize": info.CacheSize,
			"cores":     info.Cores,
			"flags":     strings.Join(info.Flags, ", "),
		})
	}
	return rows, nil
}

type Remote struct {
	base   string
	client *http.Client
}

var errNotServed = errors.New("host monitor agent does not serve this endpoint")

func NewRemote(base string, client *http.Client) *Remote {
	if client == nil {
		client = http.DefaultClient
	}
	return &Remote{base: strings.TrimRight(base, "/"), client: client}
}

func (r *Remote) Overview(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, r.get(ctx, "/overview", &out)
}

func (r *Remote) Metrics(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, r.get(ctx, "/metrics", &out)
}

// MetricsHistory asks the agent for its recorded frames; an agent without a
// recorder has none.
func (r *Remote) MetricsHistory(ctx context.Context) ([]map[string]any, error) {
	var out []map[string]any
	err := r.get(ctx, "/metrics/history", &out)
	if errors.Is(err, errNotServed) {
		return nil, nil
	}
	return out, err
}

func (r *Remote) Processes(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.get(ctx, "/processes", &out)
}

func (r *Remote) Services(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.get(ctx, "/services", &out)
}

func (r *Remote) Disks(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.get(ctx, "/disks", &out)
}

func (r *Remote) DiskIO(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.get(ctx, "/disk-io", &out)
}

func (r *Remote) Networks(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.get(ctx, "/networks", &out)
}

func (r *Remote) Connections(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.get(ctx, "/connections", &out)
}

func (r *Remote) Users(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.get(ctx, "/users", &out)
}

func (r *Remote) Sensors(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.get(ctx, "/sensors", &out)
}

func (r *Remote) CPUInfo(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.get(ctx, "/cpu", &out)
}

func (r *Remote) get(ctx context.Context, path string, dst any) error {
	u, err := url.JoinPath(r.base, path)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return errNotServed
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("host monitor agent returned %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func Handler(backend Backend) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/overview", jsonEndpoint(backend.Overview))
	mux.HandleFunc("/metrics", jsonEndpoint(backend.Metrics))
	mux.HandleFunc("/metrics/history", jsonEndpoint(backend.MetricsHistory))
	mux.HandleFunc("/processes", jsonEndpoint(backend.Processes))
	mux.HandleFunc("/services", jsonEndpoint(backend.Services))
	mux.HandleFunc("/disks", jsonEndpoint(backend.Disks))
	mux.HandleFunc("/disk-io", jsonEndpoint(backend.DiskIO))
	mux.HandleFunc("/networks", jsonEndpoint(backend.Networks))
	mux.HandleFunc("/connections", jsonEndpoint(backend.Connections))
	mux.HandleFunc("/users", jsonEndpoint(backend.Users))
	mux.HandleFunc("/sensors", jsonEndpoint(backend.Sensors))
	mux.HandleFunc("/cpu", jsonEndpoint(backend.CPUInfo))
	registerControl(mux, backend)
	return mux
}

func jsonEndpoint[T any](fn func(context.Context) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		out, err := fn(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}
}

func unixSeconds(sec uint64) string {
	if sec == 0 {
		return ""
	}
	return time.Unix(int64(sec), 0).UTC().Format(time.RFC3339)
}

func unixMillis(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func endpoint(ip string, port uint32) string {
	if ip == "" && port == 0 {
		return ""
	}
	if ip == "" {
		return strconv.Itoa(int(port))
	}
	if port == 0 {
		return ip
	}
	return ip + ":" + strconv.Itoa(int(port))
}

func joinInts(values []int32) string {
	if len(values) == 0 {
		return ""
	}
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, strconv.Itoa(int(value)))
	}
	return strings.Join(parts, ",")
}
