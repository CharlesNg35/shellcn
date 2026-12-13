package grpcplugin

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// CapabilitiesOf reports which optional plugin interfaces impl implements.
func CapabilitiesOf(impl plugin.Plugin) *pluginv1.Capabilities {
	_, checker := impl.(plugin.ConfigChecker)
	_, prober := impl.(plugin.ConfigProber)
	return &pluginv1.Capabilities{ConfigChecker: checker, ConfigProber: prober}
}

func (s *server) CheckConfig(ctx context.Context, req *pluginv1.CheckConfigRequest) (*pluginv1.CheckConfigResponse, error) {
	checker, ok := s.impl.(plugin.ConfigChecker)
	if !ok {
		return nil, StatusFromError(fmt.Errorf("%w: plugin has no config checks", plugin.ErrNotSupported))
	}
	config, err := decodeConfig(req.GetConfigJson())
	if err != nil {
		return nil, err
	}
	fields, err := checker.CheckConfig(ctx, config)
	if err != nil {
		return nil, StatusFromError(err)
	}
	if len(fields) == 0 {
		return &pluginv1.CheckConfigResponse{}, nil
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, StatusFromError(err)
	}
	return &pluginv1.CheckConfigResponse{FieldErrorsJson: data}, nil
}

func (s *server) ProbeConfig(ctx context.Context, req *pluginv1.ProbeConfigRequest) (*pluginv1.ProbeConfigResponse, error) {
	prober, ok := s.impl.(plugin.ConfigProber)
	if !ok {
		return nil, StatusFromError(fmt.Errorf("%w: plugin has no field probes", plugin.ErrNotSupported))
	}
	config, err := decodeConfig(req.GetConfigJson())
	if err != nil {
		return nil, err
	}
	probe := plugin.ProbeRequest{Field: req.GetField(), Config: config}
	if id := req.GetHostBrokerId(); id != 0 && s.broker != nil {
		cc, err := s.broker.Dial(id)
		if err != nil {
			return nil, StatusFromError(fmt.Errorf("%w: %w", plugin.ErrUnavailable, err))
		}
		defer func() { _ = cc.Close() }()
		probe.Net = newBrokerTransport(s.broker, pluginv1.NewHostClient(cc))
	}
	res, err := prober.ProbeConfig(ctx, probe)
	if err != nil {
		return nil, StatusFromError(err)
	}
	data, err := json.Marshal(res)
	if err != nil {
		return nil, StatusFromError(err)
	}
	return &pluginv1.ProbeConfigResponse{ResultJson: data}, nil
}

func decodeConfig(raw []byte) (map[string]any, error) {
	var config map[string]any
	if len(raw) == 0 {
		return config, nil
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, StatusFromError(fmt.Errorf("%w: %w", plugin.ErrInvalidInput, err))
	}
	return config, nil
}
