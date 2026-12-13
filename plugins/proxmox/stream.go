package proxmox

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

var metricsInterval = 2 * time.Second

// guestMetrics streams live CPU/memory for a VM or container by polling its
// status endpoint.
func guestMetrics(kind string) plugin.StreamHandler {
	return func(rc *plugin.RequestContext, client plugin.ClientStream) error {
		node, vmid, err := requireGuest(rc)
		if err != nil {
			return err
		}
		base := pvePath("nodes", node, kind, vmid)
		return metricsLoop(rc, client, base+"/status/current", base+"/rrddata")
	}
}

func nodeMetrics(rc *plugin.RequestContext, client plugin.ClientStream) error {
	node, err := requireNode(rc)
	if err != nil {
		return err
	}
	base := pvePath("nodes", node)
	return metricsLoop(rc, client, base+"/status", base+"/rrddata")
}

func overviewMetrics(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := sess(rc)
	if err != nil {
		return err
	}
	return plugin.ServeMetrics(rc, client, metricsInterval, func(ctx context.Context, _ time.Time) (map[string]any, error) {
		return overviewFrame(ctx, s)
	})
}

// guestRates derives live throughput from a guest's cumulative IO counters.
var guestRates = []plugin.RatePair{
	{Counter: "netIn", Rate: "netInRate"},
	{Counter: "netOut", Rate: "netOutRate"},
	{Counter: "diskRead", Rate: "diskReadRate"},
	{Counter: "diskWrite", Rate: "diskWriteRate"},
}

// rrdTimeout bounds the history fetch so a slow RRD never delays live samples.
var rrdTimeout = 5 * time.Second

func metricsLoop(rc *plugin.RequestContext, client plugin.ClientStream, statusPath, rrdPath string) error {
	s, err := sess(rc)
	if err != nil {
		return err
	}
	if err := backfill(rc.Ctx, s, client, rrdPath); err != nil {
		if rc.Ctx.Err() != nil || client.Context().Err() != nil {
			return nil
		}
		return err
	}
	var rates plugin.CounterRates
	return plugin.ServeMetrics(rc, client, metricsInterval, func(ctx context.Context, at time.Time) (map[string]any, error) {
		status, err := s.object(ctx, statusPath)
		if err != nil {
			return nil, err
		}
		frame := metricFrame(status)
		rates.Apply(frame, at, guestRates...)
		return frame, nil
	})
}

// backfill replays the last hour of the server's own RRD averages, oldest
// first and each with its own ts, so the chart opens with history. A host that
// cannot serve RRD data starts with live samples instead.
func backfill(ctx context.Context, s *Session, client plugin.ClientStream, rrdPath string) error {
	rrdCtx, cancel := context.WithTimeout(ctx, rrdTimeout)
	rows, err := s.list(rrdCtx, rrdPath+"?timeframe=hour&cf=AVERAGE")
	cancel()
	if err != nil {
		return nil
	}
	enc := json.NewEncoder(client)
	for _, f := range rrdFrames(rows, time.Now()) {
		if err := enc.Encode(f); err != nil {
			return err
		}
	}
	return nil
}

// rrdRates maps RRD columns, already averaged per second, to the rate series
// the live stream derives from counters. The counters themselves are left out:
// the next live sample would otherwise turn them into a bogus delta.
var rrdRates = map[string]string{"netin": "netInRate", "netout": "netOutRate", "diskread": "diskReadRate", "diskwrite": "diskWriteRate"}

func rrdFrames(rows []plugin.TableRow, now time.Time) []map[string]any {
	frames := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		ts := numInt(r["time"]) * 1000
		// A slot without a cpu value is one the host has no sample for yet.
		if ts <= 0 || r["cpu"] == nil || ts > now.UnixMilli() {
			continue
		}
		status := plugin.TableRow{"cpu": r["cpu"], "maxcpu": r["maxcpu"], "mem": r["mem"], "maxmem": r["maxmem"]}
		if r["memtotal"] != nil {
			status["mem"], status["maxmem"] = r["memused"], r["memtotal"]
		}
		f := metricFrame(status)
		for _, k := range []string{"uptime", "netIn", "netOut", "diskRead", "diskWrite"} {
			delete(f, k)
		}
		for col, rate := range rrdRates {
			if v, ok := r[col]; ok {
				f[rate] = round1(numFloat(v))
			}
		}
		f["ts"] = ts
		frames = append(frames, f)
	}
	sort.Slice(frames, func(i, j int) bool { return frames[i]["ts"].(int64) < frames[j]["ts"].(int64) })
	return frames
}

func metricFrame(status plugin.TableRow) map[string]any {
	cpu := round1(numFloat(status["cpu"]) * 100)
	cpuTotal := numInt(status["cpus"])
	if cpuTotal == 0 {
		cpuTotal = numInt(status["maxcpu"])
	}
	if info, ok := status["cpuinfo"].(map[string]any); ok && cpuTotal == 0 {
		cpuTotal = numInt(info["cpus"])
	}
	memUsed := numInt(status["mem"])
	memTotal := numInt(status["maxmem"])
	var memPct float64
	if memTotal > 0 {
		memPct = float64(memUsed) / float64(memTotal) * 100
	} else if mem, ok := status["memory"].(map[string]any); ok {
		if total := numFloat(mem["total"]); total > 0 {
			memUsed = numInt(mem["used"])
			memTotal = numInt(mem["total"])
			memPct = float64(memUsed) / total * 100
		}
	}
	return map[string]any{
		"cpu":       cpu,
		"cpuTotal":  cpuTotal,
		"mem":       round1(memPct),
		"memUsed":   memUsed,
		"memTotal":  memTotal,
		"diskRead":  numInt(status["diskread"]),
		"diskWrite": numInt(status["diskwrite"]),
		"netIn":     numInt(status["netin"]),
		"netOut":    numInt(status["netout"]),
		"uptime":    numInt(status["uptime"]),
	}
}

// vmConsole bridges the browser's noVNC client to the VM's authenticated RFB
// console.
func vmConsole(rc *plugin.RequestContext, client plugin.ClientStream) error {
	ch, err := rc.Session.OpenChannel(rc.Ctx, plugin.ChannelRequest{
		Kind:   plugin.StreamDesktop,
		Params: map[string]string{"node": rc.Param("node"), "vmid": rc.Param("vmid")},
	})
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()

	si, ok := ch.(interface{ ServerInit() []byte })
	if !ok {
		return fmt.Errorf("%w: console channel missing server init", plugin.ErrUnavailable)
	}
	return rfb.BridgeDesktop(client.Context(), client, ch, si.ServerInit(), false)
}

// terminalConsole bridges an xterm panel to an LXC or node shell over termproxy.
func terminalConsole(kind string) plugin.StreamHandler {
	return func(rc *plugin.RequestContext, client plugin.ClientStream) error {
		params := map[string]string{"kind": kind, "node": rc.Param("node")}
		if kind == "lxc" {
			params["vmid"] = rc.Param("vmid")
		}
		ch, err := rc.Session.OpenChannel(rc.Ctx, plugin.ChannelRequest{Kind: plugin.StreamTerminal, Params: params})
		if err != nil {
			return err
		}
		defer func() { _ = ch.Close() }()

		return plugin.ServeTerminal(client, ch)
	}
}
