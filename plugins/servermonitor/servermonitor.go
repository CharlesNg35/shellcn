// Package servermonitor implements a host monitoring plugin.
package servermonitor

import (
	"context"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type Plugin struct{}

func New() *Plugin { return &Plugin{} }

func (p *Plugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion:  plugin.CurrentAPIVersion,
		Name:        "server_monitor",
		Version:     "0.1.0",
		Title:       "Server Monitor",
		Description: "Cross-platform host monitor for CPU, memory, disks, network interfaces, processes, services, and live utilization.",
		Icon:        plugin.Lucide("activity"),
		Category:    plugin.CategoryObservability,
		Config:      configSchema(),
		Capabilities: []plugin.Capability{
			"host", "metrics", "processes", "services", "disks", "disk_io", "network", "connections", "sessions", "sensors", "cpu",
		},
		SupportedTransports: []plugin.Transport{plugin.TransportAgent},
		Agent: &plugin.AgentProfile{
			Proxy: plugin.ProxyTarget{Mode: plugin.AgentHostMonitor, Risk: plugin.RiskSafe},
			Install: []plugin.InstallArtifact{{
				Label:      "Container",
				Kind:       "docker-run",
				ConnectURL: plugin.ArtifactConnectURL{LocalhostHost: "host.docker.internal"},
				Template: "docker run -d --restart unless-stopped --name " + plugin.AgentBinary + " " +
					"{{if .LocalhostHostRequired}}--add-host={{.LocalhostHost}}:host-gateway {{end}}" +
					"--pid=host " +
					"-e HOST_PROC=/host/proc -e HOST_SYS=/host/sys -e HOST_ETC=/host/etc " +
					"-e SHELLCN_CONNECT_URL={{shellquote .ConnectURL}} " +
					"{{if .Insecure}}-e SHELLCN_INSECURE=1 {{end}}" +
					"-e SHELLCN_ENROLL_TOKEN={{shellquote .Token}} " +
					"-v /proc:/host/proc:ro -v /sys:/host/sys:ro -v /etc:/host/etc:ro " +
					"{{shellquote .Image}}",
			}, {
				Label: "Native binary",
				Kind:  "shell",
				Template: "./" + plugin.AgentBinary + " " +
					"-connect {{shellquote .ConnectURL}} " +
					"{{if .Insecure}}-insecure {{end}}" +
					"-token {{shellquote .Token}}",
			}, {
				Label: "PowerShell",
				Kind:  "powershell",
				Template: ".\\" + plugin.AgentBinary + ".exe " +
					"-connect {{shellquote .ConnectURL}} " +
					"{{if .Insecure}}-insecure {{end}}" +
					"-token {{shellquote .Token}}",
			}},
		},
		Layout:  plugin.LayoutTabs,
		Tabs:    tabs(),
		Streams: []plugin.Stream{{ID: "server_monitor.metrics", Kind: plugin.StreamMetrics, RouteID: "server_monitor.metrics"}},
	}
}

func (p *Plugin) Routes() []plugin.Route { return Routes() }

func (p *Plugin) Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	return Connect(ctx, cfg)
}

func configSchema() plugin.Schema {
	return plugin.Schema{Groups: []plugin.Group{{
		Name: "Collection",
		Fields: []plugin.Field{
			{
				Key: "metrics_interval_seconds", Label: "Metrics interval", Type: plugin.FieldStepper,
				Default: 5, Step: 1, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 60}},
				Help: "Seconds between live metric samples.",
			},
			{
				Key: "process_limit", Label: "Process limit", Type: plugin.FieldStepper,
				Default: 1000, Step: 50, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 50}, {Type: plugin.ValidatorMax, Value: 5000}},
				Help: "Maximum process rows collected per refresh.",
			},
			{
				Key: "connection_limit", Label: "Connection limit", Type: plugin.FieldStepper,
				Default: 1000, Step: 50, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 50}, {Type: plugin.ValidatorMax, Value: 10000}},
				Help: "Maximum network connection rows collected per refresh.",
			},
		},
	}}}
}

func tabs() []plugin.Panel {
	return []plugin.Panel{
		{
			Key: "overview", Label: "Overview", Icon: plugin.Lucide("layout-dashboard"), Type: plugin.PanelDashboard,
			Config: plugin.DashboardConfig{Cells: []plugin.Panel{
				{
					Key: "host", Label: "Host", Type: plugin.PanelObjectDetail, Span: 2,
					Source: &plugin.DataSource{RouteID: "server_monitor.overview"},
					Config: systemOverviewConfig(),
				},
				{
					Key: "cpumem", Label: "CPU & Memory", Type: plugin.PanelMetrics, Span: 1,
					Source: &plugin.DataSource{RouteID: "server_monitor.metrics", Method: plugin.MethodWS},
					Config: cpuMemConfig(),
				},
				{
					Key: "throughput", Label: "Throughput", Type: plugin.PanelMetrics, Span: 1,
					Source: &plugin.DataSource{RouteID: "server_monitor.metrics", Method: plugin.MethodWS},
					Config: throughputConfig(),
				},
			}},
		},
		{Key: "processes", Label: "Processes", Icon: plugin.Lucide("list-tree"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "server_monitor.processes"}, Config: liveTableConfig(processColumns(), 10000, sortBy("cpuPct"))},
		{Key: "services", Label: "Services", Icon: plugin.Lucide("settings"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "server_monitor.services"}, Config: liveTableConfig(serviceColumns(), 10000, nil)},
		{Key: "disks", Label: "Filesystems", Icon: plugin.Lucide("hard-drive"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "server_monitor.disks"}, Config: liveTableConfig(diskColumns(), 10000, sortBy("usedPct"))},
		{Key: "io", Label: "Disk IO", Icon: plugin.Lucide("activity"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "server_monitor.disk_io"}, Config: liveTableConfig(diskIOColumns(), 3000, sortBy("writeBytes"))},
		{Key: "network", Label: "Interfaces", Icon: plugin.Lucide("network"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "server_monitor.network"}, Config: liveTableConfig(networkColumns(), 3000, sortBy("bytesRecv"))},
		{Key: "connections", Label: "Connections", Icon: plugin.Lucide("radio-tower"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "server_monitor.connections"}, Config: liveTableConfig(connectionColumns(), 10000, nil)},
		{Key: "sessions", Label: "Sessions", Icon: plugin.Lucide("users"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "server_monitor.users"}, Config: liveTableConfig(userColumns(), 15000, nil)},
		{Key: "sensors", Label: "Sensors", Icon: plugin.Lucide("thermometer"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "server_monitor.sensors"}, Config: liveTableConfig(sensorColumns(), 5000, sortBy("temperature"))},
		{Key: "cpu", Label: "CPU", Icon: plugin.Lucide("cpu"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "server_monitor.cpu"}, Config: tableConfig(cpuColumns())},
		{Key: "system", Label: "System", Icon: plugin.Lucide("server"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "server_monitor.overview"}, Config: systemDetailConfig()},
	}
}

// systemOverviewConfig is the host's static facts in one flat strip; live usage
// comes from the metrics stream next to it, so the two never disagree.
func systemOverviewConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		Sections: []plugin.ObjectDetailSection{
			{Layout: plugin.SectionFacts, Fields: []plugin.ObjectDetailField{
				{Key: "hostname", Label: "Name", Copy: true},
				{Key: "platform", Label: "Platform"},
				{Key: "platformVersion", Label: "Version"},
				{Key: "kernelVersion", Label: "Kernel"},
				{Key: "kernelArch", Label: "Arch"},
				{Key: "cpuCores", Label: "Cores", Type: plugin.ColumnNumber},
				{Key: "memTotal", Label: "Memory", Type: plugin.ColumnBytes},
				{Key: "uptimeSeconds", Label: "Uptime", Type: plugin.ColumnDuration},
			}},
		},
	}
}

func systemDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{RawToggle: true}
}

// cpuMemConfig shows current CPU and memory use as meters and charts both
// over time on one shared 0–100 axis, all from the same live stream.
func cpuMemConfig() plugin.MetricsConfig {
	return plugin.MetricsConfig{
		Usage: []plugin.MetricUsage{
			{Key: "cpuPct", Label: "CPU", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "cpuPct", WarnAt: plugin.Threshold(75), CriticalAt: plugin.Threshold(90)}},
			{Key: "memPct", Label: "Memory", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "memPct", UsedKey: "memUsed", TotalKey: "memTotal", UsedType: plugin.ColumnBytes, TotalType: plugin.ColumnBytes, WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95)}},
		},
		Series: []plugin.MetricSeries{
			{Key: "cpuPct", Label: "CPU", Unit: "%", WarnAt: plugin.Threshold(75), CriticalAt: plugin.Threshold(90)},
			{Key: "memPct", Label: "Memory", Unit: "%", WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95)},
		},
	}
}

// throughputConfig charts network and disk I/O as per-second rates (derived in
// the metrics stream), kept off the percentage chart so their byte scale doesn't
// flatten it.
func throughputConfig() plugin.MetricsConfig {
	return plugin.MetricsConfig{
		Series: []plugin.MetricSeries{
			{Key: "netRecvRate", Label: "In", Unit: "bytes/s", Group: "Network"},
			{Key: "netSentRate", Label: "Out", Unit: "bytes/s", Group: "Network"},
			{Key: "diskReadRate", Label: "Read", Unit: "bytes/s", Group: "Disk"},
			{Key: "diskWriteRate", Label: "Write", Unit: "bytes/s", Group: "Disk"},
		},
	}
}

func tableConfig(columns []plugin.Column) plugin.TableConfig {
	return plugin.TableConfig{Columns: columns, EmptyText: "No records reported by this host.", Exportable: true, RowClick: plugin.RowClickDetail}
}

func liveTableConfig(columns []plugin.Column, intervalMs int, sort *plugin.SortKey) plugin.TableConfig {
	return plugin.TableConfig{
		Columns:           columns,
		RefreshIntervalMs: intervalMs,
		DefaultSort:       sort,
		EmptyText:         emptyTextFor(columns),
		Exportable:        true,
		RowClick:          plugin.RowClickDetail,
	}
}

func emptyTextFor(columns []plugin.Column) string {
	for _, column := range columns {
		switch column.Key {
		case "pid":
			return "No processes reported by this host."
		case "unit":
			return "No services reported by this host."
		case "mountpoint":
			return "No filesystems reported by this host."
		case "localAddr":
			return "No network connections reported by this host."
		case "sensor":
			return "No sensor readings reported by this host."
		}
	}
	return "No records reported by this host."
}

func sortBy(field string) *plugin.SortKey { return &plugin.SortKey{Field: field, Desc: true} }

func prec(n int) *int { return &n }

func processColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "pid", Label: "PID", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "name", Label: "Name", Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true},
		{Key: "user", Label: "User", Sortable: true, Filterable: true},
		{Key: "cpuPct", Label: "CPU", Type: plugin.ColumnPercent, Precision: prec(1), Sortable: true, Filterable: true},
		{Key: "memPct", Label: "Mem", Type: plugin.ColumnPercent, Precision: prec(1), Sortable: true, Filterable: true},
		{Key: "rss", Label: "RSS", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "threads", Label: "Threads", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "createdAt", Label: "Started", Type: plugin.ColumnDateTime, Sortable: true, Filterable: true},
		{Key: "cmdline", Label: "Command"},
	}
}

func serviceColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "unit", Label: "Unit", Sortable: true, Filterable: true},
		{Key: "active", Label: "Active", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: map[string]plugin.Severity{
			"running": plugin.SeveritySuccess, "active": plugin.SeveritySuccess,
			"stopped": plugin.SeveritySecondary, "inactive": plugin.SeveritySecondary,
			"failed": plugin.SeverityDanger,
		}},
		{Key: "sub", Label: "State", Sortable: true, Filterable: true},
		{Key: "load", Label: "Load", Sortable: true, Filterable: true},
		{Key: "description", Label: "Description"},
	}
}

func diskColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "device", Label: "Device", Sortable: true, Filterable: true},
		{Key: "mountpoint", Label: "Mount", Sortable: true, Filterable: true},
		{Key: "fstype", Label: "FS", Sortable: true, Filterable: true},
		{Key: "usedPct", Label: "Used", Type: plugin.ColumnPercent, Precision: prec(1), Sortable: true, Filterable: true},
		{Key: "total", Label: "Total", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "used", Label: "Used", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "free", Label: "Free", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "inodesUsedPct", Label: "Inodes", Type: plugin.ColumnPercent, Precision: prec(1), Sortable: true, Filterable: true},
	}
}

func diskIOColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Device", Sortable: true, Filterable: true},
		{Key: "readBytes", Label: "Read", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "writeBytes", Label: "Written", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "readCount", Label: "Reads", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "writeCount", Label: "Writes", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "readTime", Label: "Read time", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "writeTime", Label: "Write time", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "ioTime", Label: "IO time", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
	}
}

func networkColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Name", Sortable: true, Filterable: true},
		{Key: "addresses", Label: "Addresses"},
		{Key: "mtu", Label: "MTU", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "bytesRecv", Label: "In", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "bytesSent", Label: "Out", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "packetsRecv", Label: "Packets in", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "packetsSent", Label: "Packets out", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "flags", Label: "Flags"},
	}
}

func connectionColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "pid", Label: "PID", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "localAddr", Label: "Local", Sortable: true, Filterable: true},
		{Key: "remoteAddr", Label: "Remote", Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: map[string]plugin.Severity{
			"established": plugin.SeveritySuccess,
			"listen":      plugin.SeverityInfo,
			"time_wait":   plugin.SeveritySecondary,
			"close_wait":  plugin.SeverityWarn,
		}},
		{Key: "family", Label: "Family", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "type", Label: "Type", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "uids", Label: "UIDs"},
	}
}

func userColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "user", Label: "User", Sortable: true, Filterable: true},
		{Key: "terminal", Label: "Terminal", Sortable: true, Filterable: true},
		{Key: "host", Label: "Host", Sortable: true, Filterable: true},
		{Key: "startedAt", Label: "Started", Type: plugin.ColumnDateTime, Sortable: true, Filterable: true},
	}
}

func sensorColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "sensor", Label: "Sensor", Sortable: true, Filterable: true},
		{Key: "temperature", Label: "Temp °C", Type: plugin.ColumnNumber, Precision: prec(1), Sortable: true, Filterable: true},
		{Key: "high", Label: "High", Type: plugin.ColumnNumber, Precision: prec(1), Sortable: true, Filterable: true},
		{Key: "critical", Label: "Critical", Type: plugin.ColumnNumber, Precision: prec(1), Sortable: true, Filterable: true},
	}
}

func cpuColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "cpu", Label: "CPU", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "modelName", Label: "Model", Sortable: true, Filterable: true},
		{Key: "vendor", Label: "Vendor", Sortable: true, Filterable: true},
		{Key: "mhz", Label: "MHz", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "cores", Label: "Cores", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "cacheSize", Label: "Cache (KiB)", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "flags", Label: "Flags"},
	}
}

func intervalFromConfig(cfg plugin.ConnectConfig) time.Duration {
	return time.Duration(cfg.IntIn("metrics_interval_seconds", 5, 1, 60)) * time.Second
}
