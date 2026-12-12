package service

import (
	"context"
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
// transport the connection would use.
func (c *Connector) Probe(ctx context.Context, in ProbeInput) (plugin.ProbeResult, error) {
	plg, ok := c.plugins.Get(in.Protocol)
	if !ok {
		return plugin.ProbeResult{}, fmt.Errorf("%w: protocol %q", plugin.ErrNotFound, in.Protocol)
	}
	manifest, _ := c.plugins.Manifest(in.Protocol)
	prober, ok := plg.(plugin.ConfigProber)
	if !ok || !hasProbe(manifest.Config, in.Field) {
		return plugin.ProbeResult{}, fmt.Errorf("%w: field %q cannot be probed", plugin.ErrInvalidInput, in.Field)
	}
	schemaCtx := connectionSchemaContext(in.Protocol, in.Transport)
	cfg := manifest.Config.VisibleValues(manifest.Config.ValuesWithDefaults(in.Config), schemaCtx)
	for _, key := range secretKeys(manifest.Config) {
		delete(cfg, key)
	}
	var agentMode plugin.AgentMode
	if manifest.Agent != nil {
		agentMode = manifest.Agent.Proxy.Mode
	}
	net, err := transport.Build(models.Connection{
		ID: in.ConnectionID, Protocol: in.Protocol, Transport: in.Transport, Config: cfg,
	}, c.tunnels, agentMode)
	if err != nil {
		return plugin.ProbeResult{}, err
	}
	return prober.ProbeConfig(ctx, plugin.ProbeRequest{Field: in.Field, Config: cfg, Net: net})
}

func hasProbe(schema plugin.Schema, key string) bool {
	for _, g := range schema.Groups {
		for _, f := range g.Fields {
			if f.Key == key {
				return f.Probe != nil
			}
		}
	}
	return false
}
