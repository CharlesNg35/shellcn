package servermonitor

import (
	"context"
	"maps"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/hostmonitor"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const permRead = "server_monitor.read"

func Routes() []plugin.Route {
	return append(readRoutes(), controlRoutes()...)
}

func readRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "server_monitor.overview", Method: plugin.MethodGet, Path: "/overview", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.overview", Handle: Overview},
		{ID: "server_monitor.processes", Method: plugin.MethodGet, Path: "/processes", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.processes", Handle: Processes},
		{ID: "server_monitor.services", Method: plugin.MethodGet, Path: "/services", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.services", Handle: Services},
		{ID: "server_monitor.disks", Method: plugin.MethodGet, Path: "/disks", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.disks", Handle: Disks},
		{ID: "server_monitor.disk_io", Method: plugin.MethodGet, Path: "/disk-io", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.disk_io", Handle: DiskIO},
		{ID: "server_monitor.network", Method: plugin.MethodGet, Path: "/network", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.network", Handle: Networks},
		{ID: "server_monitor.connections", Method: plugin.MethodGet, Path: "/connections", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.connections", Handle: Connections},
		{ID: "server_monitor.users", Method: plugin.MethodGet, Path: "/users", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.users", Handle: Users},
		{ID: "server_monitor.sensors", Method: plugin.MethodGet, Path: "/sensors", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.sensors", Handle: Sensors},
		{ID: "server_monitor.drives", Method: plugin.MethodGet, Path: "/drives", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.drives", Handle: Drives},
		{ID: "server_monitor.cpu", Method: plugin.MethodGet, Path: "/cpu", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.cpu", Handle: CPUInfo},
		{ID: "server_monitor.metrics", Method: plugin.MethodWS, Path: "/metrics", Permission: permRead, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.metrics", Stream: Metrics},
	}
}

func Overview(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	return s.backend.Overview(rc.Ctx)
}

func Processes(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) { return b.Processes(ctx) })
}

func Services(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) { return b.Services(ctx) })
}

func Disks(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) { return b.Disks(ctx) })
}

func DiskIO(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) { return b.DiskIO(ctx) })
}

func Networks(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) { return b.Networks(ctx) })
}

func Connections(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) { return b.Connections(ctx) })
}

func Users(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) { return b.Users(ctx) })
}

func Sensors(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) { return b.Sensors(ctx) })
}

func CPUInfo(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) { return b.CPUInfo(ctx) })
}

func Drives(rc *plugin.RequestContext) (any, error) {
	return rowsPage(rc, func(ctx context.Context, b hostmonitor.Backend) ([]hostmonitor.Row, error) {
		rows, err := b.Drives(ctx)
		if err != nil {
			return nil, hostErr(err)
		}
		return rows, nil
	})
}

func rowsPage(rc *plugin.RequestContext, fetch func(context.Context, hostmonitor.Backend) ([]hostmonitor.Row, error)) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	rows, err := fetch(rc.Ctx, s.backend)
	if err != nil {
		return nil, err
	}
	return plugin.PageRows(rc, rows)
}

func Metrics(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := sess(rc)
	if err != nil {
		return err
	}
	var rates plugin.CounterRates
	// The agent's recorder is best effort: without it the chart starts live.
	if past, err := s.backend.MetricsHistory(rc.Ctx); err == nil {
		if err := plugin.WriteMetricsBackfill(client, past); err != nil {
			return nil
		}
		seedRates(&rates, past)
	}
	return plugin.ServeMetrics(rc, client, s.interval, func(ctx context.Context, at time.Time) (map[string]any, error) {
		frame, err := s.backend.Metrics(ctx)
		if err != nil {
			return nil, err
		}
		rates.Apply(frame, at, hostmonitor.MetricRates...)
		return frame, nil
	})
}

// seedRates primes the counters from the newest recorded frame, so the first
// live frame already carries throughput instead of waiting for a second one.
func seedRates(rates *plugin.CounterRates, past []map[string]any) {
	if len(past) == 0 {
		return
	}
	last := past[len(past)-1]
	var ms int64
	switch ts := last["ts"].(type) {
	case int64:
		ms = ts
	case float64:
		ms = int64(ts)
	default:
		return
	}
	rates.Apply(maps.Clone(last), time.UnixMilli(ms), hostmonitor.MetricRates...)
}
