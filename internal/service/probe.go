package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/transport"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// ProbeInput is an unsaved (or edited) connection config the user wants a
// field probed for. Secret fields are never handed to the probe.
type ProbeInput struct {
	Protocol     string
	Transport    string
	ConnectionID string
	Field        string
	Config       map[string]any
}

// Probe runs a plugin's field probe (e.g. fetching an SSH host key) through the
// transport the connection would use. The returned target holds the probe's
// declared endpoint fields for the audit log, also when the probe fails.
func (c *Connector) Probe(ctx context.Context, in ProbeInput) (plugin.ProbeResult, map[string]string, error) {
	plg, ok := c.plugins.Get(in.Protocol)
	if !ok {
		return plugin.ProbeResult{}, nil, fmt.Errorf("%w: protocol %q", plugin.ErrNotFound, in.Protocol)
	}
	manifest, _ := c.plugins.Manifest(in.Protocol)
	prober, ok := plg.(plugin.ConfigProber)
	probe := fieldProbe(manifest.Config, in.Field)
	if !ok || probe == nil {
		return plugin.ProbeResult{}, nil, fmt.Errorf("%w: field %q cannot be probed", plugin.ErrInvalidInput, in.Field)
	}
	schemaCtx := connectionSchemaContext(in.Protocol, in.Transport)
	cfg := manifest.Config.VisibleValues(manifest.Config.ValuesWithDefaults(in.Config), schemaCtx)
	for _, key := range secretKeys(manifest.Config) {
		delete(cfg, key)
	}
	target := map[string]string{}
	for _, key := range probe.Target {
		if v, ok := cfg[key]; ok && v != nil {
			target[key] = fmt.Sprint(v)
		}
	}
	var agentMode plugin.AgentMode
	if manifest.Agent != nil {
		agentMode = manifest.Agent.Proxy.Mode
	}
	net, err := transport.Build(models.Connection{
		ID: in.ConnectionID, Protocol: in.Protocol, Transport: in.Transport, Config: cfg,
	}, c.tunnels, agentMode)
	if err != nil {
		return plugin.ProbeResult{}, target, agentOfflineForProbe(err, probe.Label)
	}
	res, err := prober.ProbeConfig(ctx, plugin.ProbeRequest{Field: in.Field, Config: cfg, Net: net})
	return res, target, agentOfflineForProbe(err, probe.Label)
}

// agentOfflineForProbe says what to do when a probe needs an agent that is not
// connected, instead of only that it is offline.
func agentOfflineForProbe(err error, label string) error {
	if !errors.Is(err, plugin.ErrAgentUnavailable) {
		return err
	}
	return plugin.Explain(plugin.ErrUnavailable, "%s. Start or enrol it, then use %s again.", plugin.AgentOfflineMessage, label)
}

func fieldProbe(schema plugin.Schema, key string) *plugin.FieldProbe {
	for _, g := range schema.Groups {
		for _, f := range g.Fields {
			if f.Key == key {
				return f.Probe
			}
		}
	}
	return nil
}
