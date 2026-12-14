// Package proxmox implements the Proxmox VE protocol plugin: a deep node →
// guests/storage tree, VM/LXC/node detail views, live metrics, noVNC and xterm
// consoles, snapshots, backups, and lifecycle actions — all over the PVE REST API
// (with the console websocket bridged through the gateway transport).
package proxmox

import (
	"context"
	"fmt"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const iconSVG = `<svg xmlns="http://www.w3.org/2000/svg" xml:space="preserve" viewBox="0 34 512 444"><path d="M137.9 34.1c-10.5 0-19.7 1.9-28.5 5.7-8.6 3.8-16.2 8.9-22.9 15.6l170 186.4L426.1 55.3c-6.7-6.7-14.3-11.8-23.4-15.6-8.3-3.8-18-5.7-28-5.7-10.5 0-20.5 2.2-29.4 6.2-9.2 4-16.7 10-23.7 17l-65.2 72.2-66-72.2c-6.7-7-14.3-12.9-23.7-17-8.3-4-18.3-6.1-28.8-6.1M256.4 270l-170 186.7c6.7 6.5 14.3 11.8 22.9 15.6 8.9 3.8 18.1 5.7 28 5.7 11 0 20.5-2.4 29.4-6.2 9.4-4.3 17.5-10 24.2-17l65.5-72.2 65.4 72.2c6.7 7 14.3 12.7 23.4 17 8.9 3.8 18.6 6.2 29.4 6.2 10 0 19.7-1.9 28-5.7 9.2-3.8 16.7-9.2 23.4-15.6z" style="fill-rule:evenodd;clip-rule:evenodd"/><path d="M56 90.1c-10.8.3-21.3 2.4-30.7 6.5-9.7 4-18 9.7-25.3 16.7L129.8 256 0 398.5c7.3 7.3 15.6 12.9 25.3 17.2 9.4 4.3 19.9 6.2 30.7 6.7 11.6-.5 22.4-2.4 32.3-7.3q15-6.9 25.8-18.6l128-140.5-127.9-140.3c-7.8-7.5-16.2-13.7-26.1-18.6-10-4.6-20.5-6.7-32.1-7m399.7 0c-11.6.3-21.8 2.4-31.8 7-10 4.8-18.6 11-26.1 18.6L270.4 256l127.4 140.6q11.25 11.7 26.1 18.6c10 4.8 20.2 6.7 31.8 7.3 11.6-.5 21.5-2.4 31-6.7 10.2-4.3 18-10 25.3-17.2L382.5 256 512 113.3c-7.3-7-15.1-12.7-25.3-16.7-9.4-4.1-19.4-6.2-31-6.5" style="fill-rule:evenodd;clip-rule:evenodd;fill:#e57000"/></svg>`

type Plugin struct{}

func New() *Plugin { return &Plugin{} }

// statusSeverities colors guest/node/task/storage status badges by value.
var statusSeverities = map[string]plugin.Severity{
	"running": plugin.SeveritySuccess, "online": plugin.SeveritySuccess, "ok": plugin.SeveritySuccess, "available": plugin.SeveritySuccess, "active": plugin.SeveritySuccess, "success": plugin.SeveritySuccess,
	"stopped": plugin.SeveritySecondary, "offline": plugin.SeveritySecondary, "disabled": plugin.SeveritySecondary,
	"paused": plugin.SeverityWarn, "unknown": plugin.SeverityWarn, "warning": plugin.SeverityWarn, "warnings": plugin.SeverityWarn, "inactive": plugin.SeverityWarn, "unavailable": plugin.SeverityWarn,
	"error": plugin.SeverityDanger, "failed": plugin.SeverityDanger, "failure": plugin.SeverityDanger, "critical": plugin.SeverityDanger,
}

var templateSeverities = map[string]plugin.Severity{
	"template": plugin.SeverityInfo,
	"instance": plugin.SeveritySecondary,
}

func oneDecimal() *int { return ptr(1) }

func (p *Plugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion:          plugin.CurrentAPIVersion,
		Name:                "proxmox",
		Version:             "0.1.0",
		Title:               "Proxmox VE",
		Description:         "Proxmox Virtual Environment cockpit: nodes, VMs, containers, storage, consoles, snapshots, and backups.",
		Icon:                plugin.Icon{Type: plugin.IconSVG, Value: iconSVG},
		Category:            plugin.CategoryVirtualization,
		Config:              configSchema("proxmox"),
		Capabilities:        []plugin.Capability{"nodes", "vms", "containers", "storage", "remote_desktop", "terminal", "snapshots", "backups", "events", "health"},
		CredentialKinds:     credentialKinds(),
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Layout:              plugin.LayoutSidebarTree,
		DefaultNode:         "overview",
		Tree: []plugin.TreeGroup{
			{Key: "overview", Label: "Overview", Icon: plugin.Lucide("layout-dashboard"), Ref: &plugin.ResourceIdentity{Kind: "overview", Name: "Overview", UID: "overview"}},
			{Key: "nodes", Label: "Nodes", Icon: plugin.Lucide("server"), Source: plugin.DataSource{RouteID: "proxmox.tree.nodes"}, ResourceKind: "node"},
			{Key: "storage", Label: "Storage", Icon: plugin.Lucide("database"), Source: plugin.DataSource{RouteID: "proxmox.tree.storage"}, ResourceKind: "storage"},
		},
		Resources: resources(),
		Actions:   actions(),
		Streams: []plugin.Stream{
			{ID: "proxmox.qemu.console", Kind: plugin.StreamDesktop, RouteID: "proxmox.qemu.console"},
			{ID: "proxmox.lxc.console", Kind: plugin.StreamTerminal, RouteID: "proxmox.lxc.console"},
			{ID: "proxmox.node.shell", Kind: plugin.StreamTerminal, RouteID: "proxmox.node.shell"},
			{ID: "proxmox.qemu.metrics", Kind: plugin.StreamMetrics, RouteID: "proxmox.qemu.metrics"},
			{ID: "proxmox.lxc.metrics", Kind: plugin.StreamMetrics, RouteID: "proxmox.lxc.metrics"},
			{ID: "proxmox.node.metrics", Kind: plugin.StreamMetrics, RouteID: "proxmox.node.metrics"},
			{ID: "proxmox.overview.metrics", Kind: plugin.StreamMetrics, RouteID: "proxmox.overview.metrics"},
			{ID: "proxmox.resource.watch", Kind: plugin.StreamResource, RouteID: "proxmox.resource.watch"},
			{ID: "proxmox.object.watch", Kind: plugin.StreamResource, RouteID: "proxmox.object.watch"},
			{ID: "proxmox.timeline.watch", Kind: plugin.StreamResource, RouteID: "proxmox.timeline.watch"},
			{ID: "proxmox.task.log.watch", Kind: plugin.StreamResource, RouteID: "proxmox.task.log.watch"},
		},
		Recording: []plugin.RecordingCapability{
			{Class: plugin.RecordingDesktop, Formats: []plugin.RecordingFormat{plugin.FormatWebMCanvas}, StreamIDs: []string{"proxmox.qemu.console"}},
			{Class: plugin.RecordingTerminal, Formats: []plugin.RecordingFormat{plugin.FormatAsciicastV2}, StreamIDs: []string{"proxmox.lxc.console", "proxmox.node.shell"}, Authoritative: true},
		},
	}
}

func (p *Plugin) Routes() []plugin.Route { return Routes() }

func (p *Plugin) Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	return connect(ctx, cfg)
}

func resources() []plugin.ResourceType {
	return []plugin.ResourceType{overviewResource(), guestResource(), qemuResource(), lxcResource(), nodeResource(), storageResource(), taskResource(), healthResource(), haResource(), poolResource(), replicationResource()}
}

func listWatch(kind string) *plugin.DataSource {
	return &plugin.DataSource{RouteID: "proxmox.resource.watch", Method: plugin.MethodWS, Params: map[string]string{"kind": kind}}
}

func nodeListWatch(kind string) *plugin.DataSource {
	return &plugin.DataSource{RouteID: "proxmox.resource.watch", Method: plugin.MethodWS, Params: map[string]string{"kind": kind, "node": "${resource.uid}"}}
}

func objectWatch(kind, node, id string) *plugin.DataSource {
	return &plugin.DataSource{RouteID: "proxmox.object.watch", Method: plugin.MethodWS, Params: map[string]string{"kind": kind, "node": node, "id": id}}
}

func watchedObjectConfig(cfg plugin.ObjectDetailConfig, kind, node, id string) plugin.ObjectDetailConfig {
	cfg.Watch = objectWatch(kind, node, id)
	return cfg
}

func refreshTableConfig(cfg plugin.TableConfig, intervalMs int) plugin.TableConfig {
	cfg.RefreshIntervalMs = intervalMs
	return cfg
}

func overviewResource() plugin.ResourceType {
	dash := plugin.DashboardConfig{Cells: []plugin.Panel{
		{Key: "stats", Label: "Cluster", Type: plugin.PanelMetrics, Span: 2, Source: &plugin.DataSource{RouteID: "proxmox.overview.metrics", Method: plugin.MethodWS}, Config: overviewMetricsConfig()},
		{Key: "health", Label: "Health", Type: plugin.PanelTable, Span: 2, Source: &plugin.DataSource{RouteID: "proxmox.health.list"}, Config: plugin.TableConfig{Columns: healthColumns(), EmptyText: "No health findings.", RefreshIntervalMs: 10000}},
		{Key: "guests", Label: "Guests", Type: plugin.PanelTable, Span: 2, Source: &plugin.DataSource{RouteID: "proxmox.guest.list"}, Config: plugin.TableConfig{Columns: guestColumns(), EmptyText: "No guests found.", Watch: listWatch("guest")}},
		{Key: "tasks", Label: "Recent tasks", Type: plugin.PanelTimeline, Span: 2, Source: &plugin.DataSource{RouteID: "proxmox.timeline.list"}, Config: taskTimelineConfig(&plugin.DataSource{RouteID: "proxmox.timeline.watch", Method: plugin.MethodWS})},
		{Key: "storage", Label: "Storage", Type: plugin.PanelTable, Span: 2, Source: &plugin.DataSource{RouteID: "proxmox.storage.list"}, Config: plugin.TableConfig{Columns: storageColumns(), EmptyText: "No storage found.", Watch: listWatch("storage")}},
	}}
	return plugin.ResourceType{
		Kind:    "overview",
		Title:   "Overview",
		List:    plugin.DataSource{RouteID: "proxmox.overview.list"},
		Columns: []plugin.Column{{Key: "name", Label: "Name"}},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "Overview"},
			Tabs:   []plugin.Panel{{Key: "dashboard", Label: "Overview", Icon: plugin.Lucide("layout-dashboard"), Type: plugin.PanelDashboard, Config: dash}},
		},
	}
}

func guestColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "kindIcon", Label: "", Type: plugin.ColumnIcon, Width: "3rem"},
		{Key: "name", Label: "Name", Sortable: true, Filterable: true},
		{Key: "type", Label: "Type", Sortable: true, Filterable: true},
		{Key: "mode", Label: "Mode", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: templateSeverities},
		{Key: "vmid", Label: "VMID", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "node", Label: "Node", Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: statusSeverities},
		{Key: "cpu", Label: "CPU", Type: plugin.ColumnPercent, Sortable: true, Filterable: true, Precision: oneDecimal()},
		{Key: "mem", Label: "Memory used", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "maxmem", Label: "Memory limit", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "uptime", Label: "Uptime", Type: plugin.ColumnDuration, Sortable: true, Filterable: true},
		{Key: "tags", Label: "Tags"},
	}
}

func guestResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind:    "guest",
		Title:   "Guests",
		List:    plugin.DataSource{RouteID: "proxmox.guest.list"},
		Watch:   listWatch("guest"),
		Columns: guestColumns(),
	}
}

func snapshotColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Name", Sortable: true, Filterable: true},
		{Key: "description", Label: "Description"},
		{Key: "vmstate", Label: "RAM state", Type: plugin.ColumnBool},
		{Key: "snaptime", Label: "Created", Type: plugin.ColumnDateTime, Sortable: true, Filterable: true},
	}
}

func backupColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Volume", Sortable: true, Filterable: true},
		{Key: "guestType", Label: "Guest", Type: plugin.ColumnBadge, Sortable: true, Filterable: true},
		{Key: "storage", Label: "Storage", Sortable: true, Filterable: true},
		{Key: "protected", Label: "Protected", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "size", Label: "Size", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "format", Label: "Format"},
		{Key: "ctime", Label: "Created", Type: plugin.ColumnDateTime, Sortable: true, Filterable: true},
		{Key: "notes", Label: "Notes"},
	}
}

func guestNetworkColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Interface", Sortable: true, Filterable: true},
		{Key: "hwaddr", Label: "MAC"},
		{Key: "ipv4", Label: "IPv4"},
		{Key: "ipv6", Label: "IPv6"},
	}
}

func qemuResource() plugin.ResourceType {
	cols := guestColumns()
	lifecycle := []string{"act.qemu.start", "act.qemu.shutdown", "act.qemu.reboot", "act.qemu.stop", "act.qemu.suspend", "act.qemu.resume", "act.qemu.migrate", "act.qemu.clone", "act.qemu.resize", "act.qemu.snapshot.create", "act.qemu.backup", "act.qemu.destroy"}
	row := []string{"act.qemu.destroy"}
	return plugin.ResourceType{
		Kind: "qemu", Title: "Virtual Machines",
		List: plugin.DataSource{RouteID: "proxmox.qemu.list"}, Watch: listWatch("qemu"), Columns: cols,
		Actions: plugin.ResourceActions{Detail: lifecycle, Row: row},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}", StatusField: "status", Severities: statusSeverities},
			Tabs: []plugin.Panel{
				{Key: "summary", Label: "Summary", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "proxmox.qemu.overview", Params: guestParams()}, Config: watchedObjectConfig(guestOverviewConfig(), "qemu", "${resource.namespace}", "${resource.uid}")},
				{Key: "metrics", Label: "Metrics", Icon: plugin.Lucide("activity"), Type: plugin.PanelMetrics, Source: &plugin.DataSource{RouteID: "proxmox.qemu.metrics", Method: plugin.MethodWS, Params: guestParams()}, Config: guestMetricsConfig(), VisibleWhen: instanceOnly()},
				{Key: "console", Label: "Console", Icon: plugin.Lucide("monitor"), Type: plugin.PanelRemoteDesktop, Source: &plugin.DataSource{RouteID: "proxmox.qemu.console", Method: plugin.MethodWS, Params: guestParams()}, Config: plugin.RemoteDesktopConfig{Resize: true, Clipboard: true}, VisibleWhen: instanceOnly()},
				{Key: "snapshots", Label: "Snapshots", Icon: plugin.Lucide("camera"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.qemu.snapshots", Params: guestParams()}, Config: refreshTableConfig(plugin.TableConfig{Columns: snapshotColumns(), RowActionIDs: []string{"act.qemu.snapshot.rollback", "act.qemu.snapshot.delete"}, EmptyText: "No snapshots for this VM."}, 5000), VisibleWhen: instanceOnly()},
				{Key: "backups", Label: "Backups", Icon: plugin.Lucide("archive"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.qemu.backups", Params: guestParams()}, Config: refreshTableConfig(plugin.TableConfig{Columns: backupColumns(), RowActionIDs: []string{"act.qemu.backup.restore", "act.backup.delete"}, RowClick: plugin.RowClickSelect, EmptyText: "No backup archives found for this VM."}, 10000)},
				{Key: "network", Label: "Network", Icon: plugin.Lucide("network"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.qemu.network", Params: guestParams()}, Config: plugin.TableConfig{Columns: guestNetworkColumns(), EmptyText: "No interfaces reported (the QEMU guest agent may be off).", RefreshIntervalMs: 10000}, VisibleWhen: instanceOnly()},
				{Key: "hardware", Label: "Hardware", Icon: plugin.Lucide("cpu"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "proxmox.qemu.config", Params: guestParams()}, Config: qemuHardwareConfig()},
			},
		},
	}
}

func lxcResource() plugin.ResourceType {
	cols := guestColumns()
	lifecycle := []string{"act.lxc.start", "act.lxc.shutdown", "act.lxc.reboot", "act.lxc.stop", "act.lxc.migrate", "act.lxc.clone", "act.lxc.snapshot.create", "act.lxc.backup", "act.lxc.destroy"}
	row := []string{"act.lxc.destroy"}
	return plugin.ResourceType{
		Kind: "lxc", Title: "Containers",
		List: plugin.DataSource{RouteID: "proxmox.lxc.list"}, Watch: listWatch("lxc"), Columns: cols,
		Actions: plugin.ResourceActions{Detail: lifecycle, Row: row},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}", StatusField: "status", Severities: statusSeverities},
			Tabs: []plugin.Panel{
				{Key: "summary", Label: "Summary", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "proxmox.lxc.overview", Params: guestParams()}, Config: watchedObjectConfig(guestOverviewConfig(), "lxc", "${resource.namespace}", "${resource.uid}")},
				{Key: "metrics", Label: "Metrics", Icon: plugin.Lucide("activity"), Type: plugin.PanelMetrics, Source: &plugin.DataSource{RouteID: "proxmox.lxc.metrics", Method: plugin.MethodWS, Params: guestParams()}, Config: guestMetricsConfig(), VisibleWhen: instanceOnly()},
				{Key: "console", Label: "Console", Icon: plugin.Lucide("terminal"), Type: plugin.PanelTerminal, Source: &plugin.DataSource{RouteID: "proxmox.lxc.console", Method: plugin.MethodWS, Params: guestParams()}, Config: plugin.TerminalConfig{Zoom: true, Search: true}, VisibleWhen: instanceOnly()},
				{Key: "snapshots", Label: "Snapshots", Icon: plugin.Lucide("camera"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.lxc.snapshots", Params: guestParams()}, Config: refreshTableConfig(plugin.TableConfig{Columns: snapshotColumns(), RowActionIDs: []string{"act.lxc.snapshot.rollback", "act.lxc.snapshot.delete"}, EmptyText: "No snapshots for this container."}, 5000), VisibleWhen: instanceOnly()},
				{Key: "backups", Label: "Backups", Icon: plugin.Lucide("archive"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.lxc.backups", Params: guestParams()}, Config: refreshTableConfig(plugin.TableConfig{Columns: backupColumns(), RowActionIDs: []string{"act.lxc.backup.restore", "act.backup.delete"}, RowClick: plugin.RowClickSelect, EmptyText: "No backup archives found for this container."}, 10000)},
				{Key: "network", Label: "Network", Icon: plugin.Lucide("network"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.lxc.network", Params: guestParams()}, Config: plugin.TableConfig{Columns: guestNetworkColumns(), EmptyText: "No interfaces reported.", RefreshIntervalMs: 10000}, VisibleWhen: instanceOnly()},
				{Key: "config", Label: "Config", Icon: plugin.Lucide("code"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "proxmox.lxc.config", Params: guestParams()}, Config: lxcConfigDetail()},
			},
		},
	}
}

func nodeResource() plugin.ResourceType {
	cols := []plugin.Column{
		{Key: "name", Label: "Node", Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: statusSeverities},
		{Key: "cpu", Label: "CPU", Type: plugin.ColumnPercent, Sortable: true, Filterable: true, Precision: oneDecimal()},
		{Key: "mem", Label: "Memory", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "maxmem", Label: "Total", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "uptime", Label: "Uptime", Type: plugin.ColumnDuration, Sortable: true, Filterable: true},
	}
	nodeParam := map[string]string{"node": "${resource.uid}"}
	return plugin.ResourceType{
		Kind: "node", Title: "Nodes",
		List: plugin.DataSource{RouteID: "proxmox.node.list"}, Watch: listWatch("node"), Columns: cols,
		Actions: plugin.ResourceActions{Detail: []string{"act.node.power"}},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}", StatusField: "status", Severities: statusSeverities},
			Tabs: []plugin.Panel{
				{Key: "overview", Label: "Overview", Icon: plugin.Lucide("activity"), Type: plugin.PanelMetrics, Source: &plugin.DataSource{RouteID: "proxmox.node.metrics", Method: plugin.MethodWS, Params: nodeParam}, Config: nodeMetricsConfig()},
				{Key: "shell", Label: "Shell", Icon: plugin.Lucide("terminal"), Type: plugin.PanelTerminal, Source: &plugin.DataSource{RouteID: "proxmox.node.shell", Method: plugin.MethodWS, Params: nodeParam}, Config: plugin.TerminalConfig{Zoom: true, Search: true}},
				{Key: "status", Label: "Status", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "proxmox.node.status", Params: nodeParam}, Config: watchedObjectConfig(nodeStatusConfig(), "node", "${resource.uid}", "${resource.uid}")},
				{Key: "storage", Label: "Storage", Icon: plugin.Lucide("database"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.node.storage", Params: nodeParam}, Config: plugin.TableConfig{Columns: storageColumns(), EmptyText: "No storage is available on this node.", Watch: nodeListWatch("storage")}},
				{Key: "tasks", Label: "Task History", Icon: plugin.Lucide("list"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.node.tasks", Params: nodeParam}, Config: plugin.TableConfig{Columns: taskColumns(), RowActionIDs: []string{"act.task.stop"}, RowClick: plugin.RowClickDetail, DefaultSort: &plugin.SortKey{Field: "starttime", Desc: true}, EmptyText: "No recent tasks on this node.", RefreshIntervalMs: 3000}},
				{Key: "syslog", Label: "Syslog", Icon: plugin.Lucide("scroll-text"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.node.syslog", Params: nodeParam}, Config: plugin.TableConfig{Columns: logColumns(), EmptyText: "No syslog lines returned.", RefreshIntervalMs: 5000}},
				{Key: "updates", Label: "Updates", Icon: plugin.Lucide("package"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.node.updates", Params: nodeParam}, Config: plugin.TableConfig{Columns: updateColumns(), EmptyText: "No package updates reported.", RefreshIntervalMs: 30000}},
			},
		},
	}
}

func storageResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: "storage", Title: "Storage",
		List: plugin.DataSource{RouteID: "proxmox.storage.list"}, Watch: listWatch("storage"), Columns: storageColumns(),
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}", StatusField: "status", Severities: statusSeverities},
			Tabs: []plugin.Panel{
				{Key: "content", Label: "Content", Icon: plugin.Lucide("hard-drive"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.storage.content", Params: map[string]string{"node": "${resource.namespace}", "storage": "${resource.uid}"}}, Config: refreshTableConfig(plugin.TableConfig{Columns: contentColumns(), RowActionIDs: []string{"act.qemu.backup.restore", "act.lxc.backup.restore", "act.backup.delete"}, RowClick: plugin.RowClickSelect, EmptyText: "No content to show. If this storage is inactive or offline on the node, its backend (for example a ZFS pool) may be unavailable here."}, 10000)},
			},
		},
	}
}

func taskResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind:    "task",
		Title:   "Tasks",
		List:    plugin.DataSource{RouteID: "proxmox.task.list"},
		Watch:   listWatch("task"),
		Columns: taskColumns(),
		Actions: plugin.ResourceActions{Detail: []string{"act.task.stop"}},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.uid}", StatusField: "status", Severities: statusSeverities},
			Tabs: []plugin.Panel{
				{Key: "status", Label: "Status", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "proxmox.task.status", Params: map[string]string{"node": "${resource.namespace}", "upid": "${resource.uid}"}}, Config: watchedObjectConfig(taskStatusConfig(), "task", "${resource.namespace}", "${resource.uid}")},
				{Key: "log", Label: "Log", Icon: plugin.Lucide("scroll-text"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "proxmox.task.log", Params: map[string]string{"node": "${resource.namespace}", "upid": "${resource.uid}"}}, Config: plugin.TableConfig{Columns: []plugin.Column{{Key: "n", Label: "#", Type: plugin.ColumnNumber, Width: "5rem"}, {Key: "t", Label: "Message"}}, EmptyText: "This task has no log lines.", Watch: &plugin.DataSource{RouteID: "proxmox.task.log.watch", Method: plugin.MethodWS, Params: map[string]string{"node": "${resource.namespace}", "upid": "${resource.uid}"}}}},
			},
		},
	}
}

func storageColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Storage", Sortable: true, Filterable: true},
		{Key: "node", Label: "Node", Sortable: true, Filterable: true},
		{Key: "type", Label: "Type", Sortable: true, Filterable: true},
		{Key: "content", Label: "Content"},
		{Key: "usedPct", Label: "Used", Type: plugin.ColumnPercent, Sortable: true, Filterable: true, Precision: oneDecimal()},
		{Key: "used", Label: "Used", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "total", Label: "Total", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Severities: statusSeverities},
	}
}

func contentColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Volume", Sortable: true, Filterable: true},
		{Key: "content", Label: "Type", Sortable: true, Filterable: true},
		{Key: "format", Label: "Format"},
		{Key: "protected", Label: "Protected", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "size", Label: "Size", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "vmid", Label: "VMID"},
		{Key: "ctime", Label: "Created", Type: plugin.ColumnDateTime, Sortable: true, Filterable: true},
	}
}

func taskColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Type", Sortable: true, Filterable: true},
		{Key: "id", Label: "ID"},
		{Key: "user", Label: "User", Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Severities: statusSeverities},
		{Key: "exitstatus", Label: "Exit status", Type: plugin.ColumnBadge, Severities: statusSeverities},
		{Key: "starttime", Label: "Started", Type: plugin.ColumnDateTime, Sortable: true, Filterable: true},
		{Key: "endtime", Label: "Ended", Type: plugin.ColumnDateTime, Sortable: true, Filterable: true},
	}
}

func guestParams() map[string]string {
	return map[string]string{"node": "${resource.namespace}", "vmid": "${resource.uid}"}
}

func instanceOnly() *plugin.Condition {
	return &plugin.Condition{AllOf: []plugin.Rule{{Field: "template", Op: plugin.OpNeq, Value: true}}}
}

func guestOverviewConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		Sections: []plugin.ObjectDetailSection{
			{Title: "Identity", Fields: []plugin.ObjectDetailField{
				{Key: "name", Label: "Name"},
				{Key: "vmid", Label: "VMID"},
				{Key: "node", Label: "Node"},
				{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Severities: statusSeverities},
				{Key: "template", Label: "Template", Type: plugin.ColumnBool},
				{Key: "tags", Label: "Tags"},
			}},
			{Title: "Runtime", Fields: []plugin.ObjectDetailField{
				{Key: "cpu", Label: "CPU usage", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "cpu", TotalKey: "cpuTotal", TotalType: plugin.ColumnNumber, TotalLabel: "of", Unit: "CPU(s)", WarnAt: plugin.Threshold(75), CriticalAt: plugin.Threshold(90)}},
				{Key: "memPct", Label: "Memory usage", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "memPct", UsedKey: "mem", TotalKey: "maxmem", UsedType: plugin.ColumnBytes, TotalType: plugin.ColumnBytes, WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95)}},
				{Key: "uptime", Label: "Uptime", Type: plugin.ColumnDuration},
				{Key: "lock", Label: "Lock"},
				{Key: "ha", Label: "HA state"},
			}},
			{Title: "Allocation", Fields: []plugin.ObjectDetailField{
				{Key: "cores", Label: "Cores", Type: plugin.ColumnNumber},
				{Key: "sockets", Label: "Sockets", Type: plugin.ColumnNumber},
				{Key: "memoryConfigured", Label: "Configured maximum RAM", Type: plugin.ColumnBytes},
				{Key: "memoryMinimum", Label: "Minimum RAM (balloon)", Type: plugin.ColumnBytes},
				{Key: "memoryCurrent", Label: "Current online RAM", Type: plugin.ColumnBytes},
				{Key: "ostype", Label: "OS type"},
			}},
		},
		RawToggle: true,
	}
}

func qemuHardwareConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		Sections: []plugin.ObjectDetailSection{
			{Title: "CPU and memory", Fields: []plugin.ObjectDetailField{
				{Key: "cores", Label: "Cores", Type: plugin.ColumnNumber},
				{Key: "sockets", Label: "Sockets", Type: plugin.ColumnNumber},
				{Key: "cpu", Label: "CPU type"},
				{Key: "memory", Label: "Maximum RAM"},
				{Key: "balloon", Label: "Minimum RAM (balloon)"},
				{Key: "shares", Label: "Balloon shares", Type: plugin.ColumnNumber},
				{Key: "numa", Label: "NUMA"},
			}},
			{Title: "Boot and firmware", Fields: []plugin.ObjectDetailField{
				{Key: "bios", Label: "BIOS"},
				{Key: "machine", Label: "Machine"},
				{Key: "ostype", Label: "OS type"},
				{Key: "boot", Label: "Boot order"},
				{Key: "scsihw", Label: "SCSI controller"},
			}},
			{Title: "Disks", Fields: diskFields()},
			{Title: "Network", Fields: netFields()},
		},
		RawToggle: true,
	}
}

func lxcConfigDetail() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		Sections: []plugin.ObjectDetailSection{
			{Title: "Resources", Fields: []plugin.ObjectDetailField{
				{Key: "cores", Label: "Cores", Type: plugin.ColumnNumber},
				{Key: "memory", Label: "Memory"},
				{Key: "swap", Label: "Swap"},
				{Key: "rootfs", Label: "Root disk"},
			}},
			{Title: "Container", Fields: []plugin.ObjectDetailField{
				{Key: "hostname", Label: "Hostname"},
				{Key: "ostype", Label: "OS type"},
				{Key: "arch", Label: "Architecture"},
				{Key: "unprivileged", Label: "Unprivileged", Type: plugin.ColumnBool},
				{Key: "features", Label: "Features"},
				{Key: "tags", Label: "Tags"},
			}},
			{Title: "Network", Fields: netFields()},
			{Title: "Mount points", Fields: mountFields()},
		},
		RawToggle: true,
	}
}

func taskStatusConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		Sections: []plugin.ObjectDetailSection{{Title: "Task", Fields: []plugin.ObjectDetailField{
			{Key: "upid", Label: "UPID", Copy: true},
			{Key: "type", Label: "Type"},
			{Key: "id", Label: "ID"},
			{Key: "user", Label: "User"},
			{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Severities: statusSeverities},
			{Key: "exitstatus", Label: "Exit status", Type: plugin.ColumnBadge, Severities: statusSeverities},
			{Key: "starttime", Label: "Started", Type: plugin.ColumnDateTime},
			{Key: "endtime", Label: "Ended", Type: plugin.ColumnDateTime},
		}}},
		RawToggle: true,
	}
}

func diskFields() []plugin.ObjectDetailField {
	fields := []plugin.ObjectDetailField{}
	for _, prefix := range []string{"scsi", "virtio", "sata", "ide", "efidisk", "tpmstate", "unused"} {
		limit := 4
		if prefix == "scsi" {
			limit = 8
		}
		for i := 0; i < limit; i++ {
			key := prefix + fmt.Sprint(i)
			fields = append(fields, plugin.ObjectDetailField{Key: key, Label: key})
		}
	}
	return fields
}

func netFields() []plugin.ObjectDetailField {
	fields := []plugin.ObjectDetailField{}
	for i := 0; i < 8; i++ {
		key := "net" + fmt.Sprint(i)
		fields = append(fields, plugin.ObjectDetailField{Key: key, Label: key})
	}
	return fields
}

func mountFields() []plugin.ObjectDetailField {
	fields := []plugin.ObjectDetailField{}
	for i := 0; i < 8; i++ {
		key := "mp" + fmt.Sprint(i)
		fields = append(fields, plugin.ObjectDetailField{Key: key, Label: key})
	}
	return fields
}

func cpuMemUsage() []plugin.MetricUsage {
	return []plugin.MetricUsage{
		{Key: "cpu", Label: "CPU usage", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "cpu", TotalKey: "cpuTotal", TotalType: plugin.ColumnNumber, TotalLabel: "of", Unit: "CPU(s)", WarnAt: plugin.Threshold(75), CriticalAt: plugin.Threshold(90)}},
		{Key: "mem", Label: "Memory usage", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "mem", UsedKey: "memUsed", TotalKey: "memTotal", UsedType: plugin.ColumnBytes, TotalType: plugin.ColumnBytes, WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95)}},
	}
}

func cpuMemSeries() []plugin.MetricSeries {
	return []plugin.MetricSeries{
		{Key: "cpu", Label: "CPU", Unit: "%", WarnAt: plugin.Threshold(75), CriticalAt: plugin.Threshold(90)},
		{Key: "mem", Label: "Memory", Unit: "%", WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95)},
	}
}

// nodeMetricsConfig declares a node's CPU/memory usage rows and history.
func nodeMetricsConfig() plugin.MetricsConfig {
	return plugin.MetricsConfig{
		Stats:  []plugin.MetricStat{{Key: "uptime", Label: "Uptime", Unit: "s"}},
		Usage:  cpuMemUsage(),
		Series: cpuMemSeries(),
	}
}

// guestMetricsConfig adds a guest's disk and network throughput to the CPU and
// memory view: cumulative totals as stats, per-second rates as series.
func guestMetricsConfig() plugin.MetricsConfig {
	return plugin.MetricsConfig{
		Stats: []plugin.MetricStat{
			{Key: "uptime", Label: "Uptime", Unit: "s"},
			{Key: "diskRead", Label: "Disk read", Unit: "bytes"},
			{Key: "diskWrite", Label: "Disk write", Unit: "bytes"},
			{Key: "netIn", Label: "Net in", Unit: "bytes"},
			{Key: "netOut", Label: "Net out", Unit: "bytes"},
		},
		Usage: cpuMemUsage(),
		Series: append(cpuMemSeries(),
			plugin.MetricSeries{Key: "netInRate", Label: "Net in", Unit: "bytes/s"},
			plugin.MetricSeries{Key: "netOutRate", Label: "Net out", Unit: "bytes/s"},
			plugin.MetricSeries{Key: "diskReadRate", Label: "Disk read", Unit: "bytes/s"},
			plugin.MetricSeries{Key: "diskWriteRate", Label: "Disk write", Unit: "bytes/s"},
		),
	}
}

func actions() []plugin.Action {
	acts := append(lifecycleActions("qemu"), lifecycleActions("lxc")...)
	acts = append(
		acts,
		plugin.Action{
			ID: "act.node.power", Label: "Power", Icon: plugin.Lucide("power"), RouteID: "proxmox.node.power",
			Params:  map[string]string{"node": "${resource.uid}"},
			Confirm: true, ConfirmText: "Running guests are affected.",
			Noun: &plugin.Noun{One: "node", Other: "nodes"}, Verb: "Reboot or shut down",
			SuccessText: "Power command sent to ${resource.name}",
		},
		plugin.Action{
			ID: "act.task.stop", Label: "Stop", Icon: plugin.Lucide("square"), RouteID: "proxmox.task.stop",
			Params:      map[string]string{"node": "${resource.namespace}", "upid": "${resource.uid}"},
			Confirm:     true,
			EnabledWhen: whenStatus("running"),
			Bulk:        true,
			Noun:        &plugin.Noun{One: "task", Other: "tasks"},
		},
	)
	return append(acts, plugin.Action{
		ID: "act.backup.delete", Label: "Delete backup", Icon: plugin.Lucide("trash"), RouteID: "proxmox.backup.delete",
		Params:  map[string]string{"node": "${resource.namespace}", "storage": "${resource.name}", "volume": "${resource.uid}"},
		Confirm: true, ConfirmText: "This cannot be undone.",
		VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "content", Op: plugin.OpEq, Value: "backup"}}},
		Bulk:        true,
		Noun:        &plugin.Noun{One: "backup archive", Other: "backup archives"}, Verb: "Delete", Target: "${resource.uid}",
	})
}

// whenStatus gates a guest action on the row's "status" field (running/stopped).
func whenStatus(statuses ...string) *plugin.Condition {
	return &plugin.Condition{AllOf: []plugin.Rule{{Field: "status", Op: plugin.OpIn, Value: statuses}}}
}

func lifecycleActions(kind string) []plugin.Action {
	gp := guestParams()
	acts := []plugin.Action{
		{ID: "act." + kind + ".start", Label: "Start", Icon: plugin.Lucide("play"), RouteID: "proxmox." + kind + ".start", Params: gp, EnabledWhen: whenStatus("stopped"), VisibleWhen: instanceOnly(), Group: "Power"},
		{ID: "act." + kind + ".shutdown", Label: "Shutdown", Icon: plugin.Lucide("power"), RouteID: "proxmox." + kind + ".shutdown", Params: gp, Confirm: true, ConfirmText: "Gracefully shut down this guest?", EnabledWhen: whenStatus("running"), VisibleWhen: instanceOnly(), Group: "Power"},
		{ID: "act." + kind + ".reboot", Label: "Reboot", Icon: plugin.Lucide("rotate-cw"), RouteID: "proxmox." + kind + ".reboot", Params: gp, Confirm: true, ConfirmText: "Reboot this guest?", EnabledWhen: whenStatus("running"), VisibleWhen: instanceOnly(), Group: "Power"},
		{ID: "act." + kind + ".stop", Label: "Stop", Icon: plugin.Lucide("square"), RouteID: "proxmox." + kind + ".stop", Params: gp, Confirm: true, ConfirmText: "Force stop this guest? Unsaved state is lost.", EnabledWhen: whenStatus("running"), VisibleWhen: instanceOnly(), Group: "Power"},
		{ID: "act." + kind + ".migrate", Label: "Migrate", Icon: plugin.Lucide("route"), RouteID: "proxmox." + kind + ".migrate", Params: gp, VisibleWhen: instanceOnly(), Group: "Manage"},
		{ID: "act." + kind + ".snapshot.create", Label: "Snapshot", Icon: plugin.Lucide("camera"), RouteID: "proxmox." + kind + ".snapshot.create", Params: gp, OnSuccess: &plugin.ActionSuccess{SelectTab: "snapshots"}, VisibleWhen: instanceOnly(), Group: "Snapshots"},
		{ID: "act." + kind + ".backup", Label: "Backup now", Icon: plugin.Lucide("archive"), RouteID: "proxmox." + kind + ".backup", Params: gp, OnSuccess: &plugin.ActionSuccess{SelectTab: "backups"}, VisibleWhen: instanceOnly(), Group: "Snapshots", SuccessText: "Backup of ${resource.name} started"},
		{ID: "act." + kind + ".clone", Label: "Clone", Icon: plugin.Lucide("copy"), RouteID: "proxmox." + kind + ".clone", Params: gp, Group: "Manage"},
		{ID: "act." + kind + ".destroy", Label: "Destroy", Icon: plugin.Lucide("trash-2"), RouteID: "proxmox." + kind + ".destroy", Params: gp, Confirm: true, ConfirmText: "Destroy this guest and all its disks? This cannot be undone.", EnabledWhen: whenStatus("stopped")},
	}
	if kind == "qemu" {
		acts = append(
			acts,
			plugin.Action{ID: "act.qemu.suspend", Label: "Suspend", Icon: plugin.Lucide("power-off"), RouteID: "proxmox.qemu.suspend", Params: gp, Confirm: true, ConfirmText: "Suspend this VM to disk?", EnabledWhen: whenStatus("running"), VisibleWhen: instanceOnly(), Group: "Power"},
			plugin.Action{ID: "act.qemu.resume", Label: "Resume", Icon: plugin.Lucide("play"), RouteID: "proxmox.qemu.resume", Params: gp, VisibleWhen: instanceOnly(), Group: "Power"},
			plugin.Action{ID: "act.qemu.resize", Label: "Resize disk", Icon: plugin.Lucide("scaling"), RouteID: "proxmox.qemu.resize", Params: gp, VisibleWhen: instanceOnly(), Group: "Manage"},
		)
	}
	snapParams := map[string]string{"node": "${resource.namespace}", "vmid": "${record.vmid}", "snapname": "${resource.uid}"}
	snapshot := &plugin.Noun{One: "snapshot", Other: "snapshots"}
	return append(
		acts,
		plugin.Action{ID: "act." + kind + ".snapshot.rollback", Label: "Roll back", Icon: plugin.Lucide("rotate-ccw"), RouteID: "proxmox." + kind + ".snapshot.rollback", Params: snapParams, Confirm: true, ConfirmText: "Everything since it was taken is lost.", VisibleWhen: instanceOnly(), Noun: snapshot, Verb: "Roll back to", SuccessText: "Rolled back to snapshot ${resource.name}"},
		plugin.Action{ID: "act." + kind + ".snapshot.delete", Label: "Delete", Icon: plugin.Lucide("trash"), RouteID: "proxmox." + kind + ".snapshot.delete", Params: snapParams, Confirm: true, VisibleWhen: instanceOnly(), Bulk: true, Noun: snapshot},
		plugin.Action{ID: "act." + kind + ".backup.restore", Label: "Restore", Icon: plugin.Lucide("upload"), RouteID: "proxmox." + kind + ".restore", Params: map[string]string{"node": "${resource.namespace}", "archive": "${resource.uid}"}, Confirm: true, Target: "${option.vmid}", ConfirmText: "Restore this backup archive into ${option.vmid}.", ConfirmNotes: []plugin.ConfirmNote{{When: overwrites(), Text: "${option.vmid} and its current disks are replaced."}}, ConfirmPhrase: "${input.vmid}", VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "content", Op: plugin.OpEq, Value: "backup"}, {Field: "guestType", Op: plugin.OpEq, Value: kind}}}},
	)
}
