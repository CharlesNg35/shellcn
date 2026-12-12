package proxmox

import (
	"context"
	"fmt"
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
		path := pvePath("nodes", node, kind, vmid, "status", "current")
		return metricsLoop(rc, client, path)
	}
}

func nodeMetrics(rc *plugin.RequestContext, client plugin.ClientStream) error {
	node, err := requireNode(rc)
	if err != nil {
		return err
	}
	return metricsLoop(rc, client, pvePath("nodes", node, "status"))
}

func overviewMetrics(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := sess(rc)
	if err != nil {
		return err
	}
	return plugin.ServeMetrics(rc, client, metricsInterval, func(ctx context.Context, at time.Time) (map[string]any, error) {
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

func metricsLoop(rc *plugin.RequestContext, client plugin.ClientStream, statusPath string) error {
	s, err := sess(rc)
	if err != nil {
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

func metricFrame(status plugin.TableRow) map[string]any {
	cpu := round1(numFloat(status["cpu"]) * 100)
	cpuTotal := numInt(status["cpus"])
	if cpuTotal == 0 {
		cpuTotal = numInt(status["maxcpu"])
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
