package extplugin

import (
	"context"
	"encoding/json"
	"time"

	"github.com/charlesng35/shellcn/internal/pluginregistry"
	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// capabilityTimeout bounds a config check or probe, so a hung plugin cannot
// hold the user's save or probe request (and the probe's Host service) open.
const capabilityTimeout = 30 * time.Second

// DeclaresCapability reports the optional interfaces the subprocess declared;
// grpcPlugin carries both methods, so the core asks rather than type-asserts.
func (g *grpcPlugin) DeclaresCapability(c pluginregistry.Capability) bool {
	switch c {
	case pluginregistry.CapConfigChecker:
		return g.caps.GetConfigChecker()
	case pluginregistry.CapConfigProber:
		return g.caps.GetConfigProber()
	}
	return false
}

func (g *grpcPlugin) CheckConfig(ctx context.Context, config map[string]any) ([]plugin.FieldError, error) {
	return g.checkConfig(ctx, config)
}

func (g *grpcPlugin) ProbeConfig(ctx context.Context, req plugin.ProbeRequest) (plugin.ProbeResult, error) {
	return g.probeConfig(ctx, req)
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
