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
		Description: "Cross-platform host monitor: live CPU, memory, disk and network use, drives and SMART health, sensors, and processes and services you can signal, renice, start, stop and read the journal of.",
		Icon:        plugin.Lucide("activity"),
		Category:    plugin.CategoryObservability,
		Config:      configSchema(),
		Capabilities: []plugin.Capability{
			"host", "metrics", "processes", "services", "disks", "drives", "disk_io", "network", "connections", "sessions", "sensors", "cpu",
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
					"--pid=host --network host --user 0 " +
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
		Actions: actions(),
		Streams: []plugin.Stream{
			{ID: "server_monitor.metrics", Kind: plugin.StreamMetrics, RouteID: "server_monitor.metrics"},
			{ID: "server_monitor.service.journal", Kind: plugin.StreamLogs, RouteID: "server_monitor.service.journal"},
		},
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
	out := []plugin.Panel{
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
	}
	out = append(out, tableTabs()...)
	return append(out, plugin.Panel{Key: "system", Label: "System", Icon: plugin.Lucide("server"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "server_monitor.overview"}, Config: systemDetailConfig()})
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
	f := func(key, label string) plugin.ObjectDetailField {
		return plugin.ObjectDetailField{Key: key, Label: label}
	}
	typed := func(key, label string, t plugin.ColumnType) plugin.ObjectDetailField {
		return plugin.ObjectDetailField{Key: key, Label: label, Type: t}
	}
	return plugin.ObjectDetailConfig{
		RawToggle: true,
		Sections: []plugin.ObjectDetailSection{
			{Title: "Operating system", Fields: []plugin.ObjectDetailField{
				{Key: "hostname", Label: "Hostname", Copy: true},
				f("platform", "Distribution"), f("platformVersion", "Version"), f("platformFamily", "Family"),
				f("kernelVersion", "Kernel"), f("kernelArch", "Architecture"),
				typed("bootTime", "Booted", plugin.ColumnDateTime), typed("uptimeSeconds", "Uptime", plugin.ColumnDuration),
				f("virtualizationSystem", "Virtualization"), f("virtualizationRole", "Virtualization role"),
			}},
			{Title: "Hardware", Fields: []plugin.ObjectDetailField{
				f("cpuModel", "CPU"), f("cpuVendor", "Vendor"), f("cpuCores", "Logical cores"), f("cpuMhz", "Clock (MHz)"),
				typed("memTotal", "Memory", plugin.ColumnBytes), typed("swapTotal", "Swap", plugin.ColumnBytes),
			}},
			{Title: "Agent", Fields: []plugin.ObjectDetailField{
				f("agentVersion", "Version"), typed("readOnly", "Read-only", plugin.ColumnBool),
				f("processes", "Processes"), f("sessions", "Sessions"),
			}},
		},
	}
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

func intervalFromConfig(cfg plugin.ConnectConfig) time.Duration {
	return time.Duration(cfg.IntIn("metrics_interval_seconds", 5, 1, 60)) * time.Second
}
