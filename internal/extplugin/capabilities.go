package extplugin

import (
	"context"
	"encoding/json"
	"time"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// capabilityTimeout bounds a config check or probe, so a hung plugin cannot
// hold the user's save or probe request (and the probe's Host service) open.
const capabilityTimeout = 30 * time.Second

// withCapabilities returns g exposing exactly the optional plugin interfaces
// the subprocess declared, so the core detects them as for a built-in plugin
// (a probe declared without a prober is refused at registration either way).
func withCapabilities(g *grpcPlugin, caps *pluginv1.Capabilities) plugin.Plugin {
	switch {
	case caps.GetConfigChecker() && caps.GetConfigProber():
		return &checkerProberPlugin{g}
	case caps.GetConfigChecker():
		return &checkerPlugin{g}
	case caps.GetConfigProber():
		return &proberPlugin{g}
	default:
		return g
	}
}

type checkerPlugin struct{ *grpcPlugin }

func (p *checkerPlugin) CheckConfig(ctx context.Context, config map[string]any) ([]plugin.FieldError, error) {
	return p.checkConfig(ctx, config)
}

type proberPlugin struct{ *grpcPlugin }

func (p *proberPlugin) ProbeConfig(ctx context.Context, req plugin.ProbeRequest) (plugin.ProbeResult, error) {
	return p.probeConfig(ctx, req)
}

type checkerProberPlugin struct{ *grpcPlugin }

func (p *checkerProberPlugin) CheckConfig(ctx context.Context, config map[string]any) ([]plugin.FieldError, error) {
	return p.checkConfig(ctx, config)
}

func (p *checkerProberPlugin) ProbeConfig(ctx context.Context, req plugin.ProbeRequest) (plugin.ProbeResult, error) {
	return p.probeConfig(ctx, req)
}

func (g *grpcPlugin) checkConfig(ctx context.Context, config map[string]any) ([]plugin.FieldError, error) {
	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, capabilityTimeout)
	defer cancel()
	client, _ := g.ref.get()
	resp, err := client.CheckConfig(ctx, &pluginv1.CheckConfigRequest{ConfigJson: data})
	if err != nil {
		return nil, grpcplugin.ErrorFromStatus(err)
	}
	raw := resp.GetFieldErrorsJson()
	if len(raw) == 0 {
		return nil, nil
	}
	var fields []plugin.FieldError
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	return fields, nil
}

func (g *grpcPlugin) probeConfig(ctx context.Context, req plugin.ProbeRequest) (plugin.ProbeResult, error) {
	data, err := json.Marshal(req.Config)
	if err != nil {
		return plugin.ProbeResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, capabilityTimeout)
	defer cancel()
	client, broker := g.ref.get()
	host := g.serveHost(broker, req.Net, nil)
	defer host.stop()
	resp, err := client.ProbeConfig(ctx, &pluginv1.ProbeConfigRequest{
		Field: req.Field, ConfigJson: data, HostBrokerId: host.id,
	})
	if err != nil {
		return plugin.ProbeResult{}, grpcplugin.ErrorFromStatus(err)
	}
	var res plugin.ProbeResult
	if err := json.Unmarshal(resp.GetResultJson(), &res); err != nil {
		return plugin.ProbeResult{}, err
	}
	return res, nil
}
