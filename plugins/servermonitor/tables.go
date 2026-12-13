package servermonitor

import "github.com/charlesng35/shellcn/sdk/plugin"

func tableTabs() []plugin.Panel {
	return []plugin.Panel{
		tableTab("processes", "Processes", "list-tree", "server_monitor.processes", processTable()),
		tableTab("services", "Services", "settings", "server_monitor.services", serviceTable()),
		tableTab("disks", "Filesystems", "hard-drive", "server_monitor.disks", liveTable(diskColumns(), 10000, sortBy("usedPct"),
			"No filesystems reported by this host.")),
		tableTab("drives", "Drives", "disc", "server_monitor.drives", liveTable(driveColumns(), 60000, &plugin.SortKey{Field: "name"},
			"No physical drives reported. Virtual machines and containers often expose none; drives are read from /sys/block.")),
		tableTab("io", "Disk IO", "activity", "server_monitor.disk_io", liveTable(diskIOColumns(), 3000, sortBy("utilPct"),
			"No block devices reported by this host.")),
		tableTab("network", "Interfaces", "network", "server_monitor.network", liveTable(networkColumns(), 3000, sortBy("recvRate"),
			"No network interfaces reported by this host.")),
		tableTab("connections", "Connections", "radio-tower", "server_monitor.connections", liveTable(connectionColumns(), 10000, nil,
			"No network connections reported by this host.")),
		tableTab("sessions", "Sessions", "users", "server_monitor.users", liveTable(userColumns(), 15000, nil,
			"No one is logged in to this host.")),
		tableTab("sensors", "Sensors", "thermometer", "server_monitor.sensors", liveTable(sensorColumns(), 5000, sortBy("temperature"),
			"No temperature sensors reported. Virtual machines and containers usually expose none.")),
		tableTab("cpu", "CPU", "cpu", "server_monitor.cpu", plugin.TableConfig{
			Columns: cpuColumns(), EmptyText: "No CPU details reported by this host.", Exportable: true, RowClick: plugin.RowClickDetail,
		}),
	}
}

func tableTab(key, label, icon, routeID string, cfg plugin.TableConfig) plugin.Panel {
	return plugin.Panel{Key: key, Label: label, Icon: plugin.Lucide(icon), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: routeID}, Config: cfg}
}

func liveTable(columns []plugin.Column, intervalMs int, sort *plugin.SortKey, empty string) plugin.TableConfig {
	return plugin.TableConfig{
		Columns:           columns,
		RefreshIntervalMs: intervalMs,
		DefaultSort:       sort,
		EmptyText:         empty,
		Exportable:        true,
		RowClick:          plugin.RowClickDetail,
	}
}

func processTable() plugin.TableConfig {
	cfg := liveTable(processColumns(), 10000, sortBy("cpuPct"), "No processes reported by this host.")
	cfg.RowActionIDs = []string{actTerminate, actKill}
	cfg.MenuActionIDs = []string{actTerminate, actKill, actSendSignal, actRenice, actRaisePriority}
	return cfg
}

func serviceTable() plugin.TableConfig {
	cfg := liveTable(serviceColumns(), 10000, &plugin.SortKey{Field: "unit"},
		"No services reported. Services come from systemd; run the native agent on the host to list and control them.")
	cfg.RowActionIDs = []string{actServiceStart, actServiceStop, actServiceRestart}
	cfg.MenuActionIDs = []string{actServiceLogs, actServiceStart, actServiceStop, actServiceRestart, actServiceReload, actServiceEnable, actServiceDisable}
	return cfg
}

func sortBy(field string) *plugin.SortKey { return &plugin.SortKey{Field: field, Desc: true} }

func prec(n int) *int { return &n }

func column(key, label string, typ plugin.ColumnType) plugin.Column {
	return plugin.Column{Key: key, Label: label, Type: typ, Sortable: true, Filterable: true}
}

func precise(c plugin.Column, digits int) plugin.Column {
	c.Precision = prec(digits)
	return c
}

func badge(key, label string, severities map[string]plugin.Severity) plugin.Column {
	c := column(key, label, plugin.ColumnBadge)
	c.Severities = severities
	return c
}

// statusSeverities colours every threshold badge the same way.
var statusSeverities = map[string]plugin.Severity{
	"ok": plugin.SeveritySuccess, "passed": plugin.SeveritySuccess, "up": plugin.SeveritySuccess,
	"warn": plugin.SeverityWarn, "high": plugin.SeverityWarn,
	"critical": plugin.SeverityDanger, "failing": plugin.SeverityDanger,
	"down": plugin.SeveritySecondary, "unknown": plugin.SeveritySecondary, "unavailable": plugin.SeveritySecondary,
}

func processColumns() []plugin.Column {
	return []plugin.Column{
		column("pid", "PID", plugin.ColumnNumber),
		column("name", "Name", plugin.ColumnText),
		badge("status", "Status", map[string]plugin.Severity{
			"running": plugin.SeveritySuccess, "sleep": plugin.SeveritySecondary, "idle": plugin.SeveritySecondary,
			"stop": plugin.SeverityWarn, "zombie": plugin.SeverityDanger, "wait": plugin.SeverityInfo,
		}),
		column("user", "User", plugin.ColumnText),
		precise(column("cpuPct", "CPU", plugin.ColumnPercent), 1),
		precise(column("memPct", "Mem", plugin.ColumnPercent), 1),
		column("rss", "RSS", plugin.ColumnBytes),
		column("threads", "Threads", plugin.ColumnNumber),
		column("nice", "Nice", plugin.ColumnNumber),
		column("ppid", "Parent", plugin.ColumnNumber),
		column("createdAt", "Started", plugin.ColumnDateTime),
		{Key: "cmdline", Label: "Command", Filterable: true},
	}
}

func serviceColumns() []plugin.Column {
	return []plugin.Column{
		column("unit", "Unit", plugin.ColumnText),
		badge("active", "Active", map[string]plugin.Severity{
			"running": plugin.SeveritySuccess, "active": plugin.SeveritySuccess,
			"stopped": plugin.SeveritySecondary, "inactive": plugin.SeveritySecondary,
			"activating": plugin.SeverityInfo, "deactivating": plugin.SeverityInfo, "reloading": plugin.SeverityInfo,
			"failed": plugin.SeverityDanger,
		}),
		column("sub", "State", plugin.ColumnText),
		badge("startup", "Startup", map[string]plugin.Severity{
			"enabled": plugin.SeveritySuccess, "enabled-runtime": plugin.SeveritySuccess,
			"disabled": plugin.SeveritySecondary, "static": plugin.SeverityInfo, "indirect": plugin.SeverityInfo,
			"masked": plugin.SeverityDanger, "generated": plugin.SeverityInfo,
		}),
		{Key: "description", Label: "Description", Filterable: true},
		column("load", "Load", plugin.ColumnText),
	}
}

func diskColumns() []plugin.Column {
	return []plugin.Column{
		column("mountpoint", "Mount", plugin.ColumnText),
		badge("status", "Status", statusSeverities),
		precise(column("usedPct", "Used", plugin.ColumnPercent), 1),
		column("free", "Free", plugin.ColumnBytes),
		column("used", "Used space", plugin.ColumnBytes),
		column("total", "Size", plugin.ColumnBytes),
		precise(column("inodesUsedPct", "Inodes", plugin.ColumnPercent), 1),
		column("device", "Device", plugin.ColumnText),
		column("fstype", "FS", plugin.ColumnText),
	}
}

func driveColumns() []plugin.Column {
	return []plugin.Column{
		column("name", "Device", plugin.ColumnText),
		column("model", "Model", plugin.ColumnText),
		column("type", "Type", plugin.ColumnText),
		column("size", "Size", plugin.ColumnBytes),
		badge("health", "SMART", statusSeverities),
		precise(column("temperature", "Temp °C", plugin.ColumnNumber), 0),
		column("powerOnSeconds", "Powered on", plugin.ColumnDuration),
		column("reallocated", "Reallocated", plugin.ColumnNumber),
		precise(column("wearPct", "Wear", plugin.ColumnPercent), 0),
		column("mediaErrors", "Media errors", plugin.ColumnNumber),
		column("serial", "Serial", plugin.ColumnText),
		column("removable", "Removable", plugin.ColumnBool),
	}
}

func diskIOColumns() []plugin.Column {
	return []plugin.Column{
		column("name", "Device", plugin.ColumnText),
		precise(column("utilPct", "Busy", plugin.ColumnPercent), 1),
		column("readRate", "Read/s", plugin.ColumnBytes),
		column("writeRate", "Write/s", plugin.ColumnBytes),
		precise(column("readIops", "Reads/s", plugin.ColumnNumber), 1),
		precise(column("writeIops", "Writes/s", plugin.ColumnNumber), 1),
		column("readBytes", "Read total", plugin.ColumnBytes),
		column("writeBytes", "Written total", plugin.ColumnBytes),
		column("ioTime", "Busy time", plugin.ColumnDuration),
	}
}

func networkColumns() []plugin.Column {
	return []plugin.Column{
		column("name", "Interface", plugin.ColumnText),
		badge("state", "Link", statusSeverities),
		column("recvRate", "In/s", plugin.ColumnBytes),
		column("sentRate", "Out/s", plugin.ColumnBytes),
		{Key: "addresses", Label: "Addresses", Filterable: true},
		{Key: "speed", Label: "Speed", Filterable: true},
		column("errors", "Errors", plugin.ColumnNumber),
		column("drops", "Drops", plugin.ColumnNumber),
		column("bytesRecv", "In total", plugin.ColumnBytes),
		column("bytesSent", "Out total", plugin.ColumnBytes),
		column("mtu", "MTU", plugin.ColumnNumber),
		column("hardware", "MAC", plugin.ColumnText),
	}
}

func connectionColumns() []plugin.Column {
	return []plugin.Column{
		column("pid", "PID", plugin.ColumnNumber),
		column("localAddr", "Local", plugin.ColumnText),
		column("remoteAddr", "Remote", plugin.ColumnText),
		badge("status", "Status", map[string]plugin.Severity{
			"established": plugin.SeveritySuccess,
			"listen":      plugin.SeverityInfo,
			"time_wait":   plugin.SeveritySecondary,
			"close_wait":  plugin.SeverityWarn,
		}),
		column("family", "Family", plugin.ColumnNumber),
		column("type", "Type", plugin.ColumnNumber),
		{Key: "uids", Label: "UIDs"},
	}
}

func userColumns() []plugin.Column {
	return []plugin.Column{
		column("user", "User", plugin.ColumnText),
		column("terminal", "Terminal", plugin.ColumnText),
		column("host", "Host", plugin.ColumnText),
		column("startedAt", "Started", plugin.ColumnDateTime),
	}
}

func sensorColumns() []plugin.Column {
	return []plugin.Column{
		column("sensor", "Sensor", plugin.ColumnText),
		badge("status", "Status", statusSeverities),
		precise(column("temperature", "Temp °C", plugin.ColumnNumber), 1),
		precise(column("high", "High °C", plugin.ColumnNumber), 1),
		precise(column("critical", "Critical °C", plugin.ColumnNumber), 1),
	}
}

func cpuColumns() []plugin.Column {
	return []plugin.Column{
		column("cpu", "CPU", plugin.ColumnNumber),
		column("modelName", "Model", plugin.ColumnText),
		column("vendor", "Vendor", plugin.ColumnText),
		column("mhz", "MHz", plugin.ColumnNumber),
		column("cores", "Cores", plugin.ColumnNumber),
		column("cacheSize", "Cache (KiB)", plugin.ColumnNumber),
		{Key: "flags", Label: "Flags"},
	}
}
