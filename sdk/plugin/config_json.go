package plugin

import (
	"encoding/json"
	"fmt"
)

// panelConfigDecoders rebuilds the concrete PanelConfig for a panel type. The
// type is the discriminator, so the wire form needs no extra tag.
var panelConfigDecoders = map[PanelType]func(json.RawMessage) (PanelConfig, error){
	PanelTable:         func(r json.RawMessage) (PanelConfig, error) { return decode[TableConfig](r) },
	PanelFileBrowser:   func(r json.RawMessage) (PanelConfig, error) { return decode[FileBrowserConfig](r) },
	PanelForm:          func(r json.RawMessage) (PanelConfig, error) { return decode[FormPanelConfig](r) },
	PanelDashboard:     func(r json.RawMessage) (PanelConfig, error) { return decode[DashboardConfig](r) },
	PanelMetrics:       func(r json.RawMessage) (PanelConfig, error) { return decode[MetricsConfig](r) },
	PanelGraph:         func(r json.RawMessage) (PanelConfig, error) { return decode[GraphConfig](r) },
	PanelTrace:         func(r json.RawMessage) (PanelConfig, error) { return decode[TraceConfig](r) },
	PanelKV:            func(r json.RawMessage) (PanelConfig, error) { return decode[KVConfig](r) },
	PanelLogStream:     func(r json.RawMessage) (PanelConfig, error) { return decode[LogStreamConfig](r) },
	PanelTerminal:      func(r json.RawMessage) (PanelConfig, error) { return decode[TerminalConfig](r) },
	PanelTerminalGrid:  func(r json.RawMessage) (PanelConfig, error) { return decode[TerminalGridConfig](r) },
	PanelCodeEditor:    func(r json.RawMessage) (PanelConfig, error) { return decode[CodeEditorConfig](r) },
	PanelDiff:          func(r json.RawMessage) (PanelConfig, error) { return decode[DiffConfig](r) },
	PanelDocument:      func(r json.RawMessage) (PanelConfig, error) { return decode[DocumentConfig](r) },
	PanelQueryEditor:   func(r json.RawMessage) (PanelConfig, error) { return decode[QueryEditorConfig](r) },
	PanelHTTPClient:    func(r json.RawMessage) (PanelConfig, error) { return decode[HTTPClientConfig](r) },
	PanelRemoteDesktop: func(r json.RawMessage) (PanelConfig, error) { return decode[RemoteDesktopConfig](r) },
	PanelObjectDetail:  func(r json.RawMessage) (PanelConfig, error) { return decode[ObjectDetailConfig](r) },
	PanelTimeline:      func(r json.RawMessage) (PanelConfig, error) { return decode[TimelineConfig](r) },
	PanelTaskProgress:  func(r json.RawMessage) (PanelConfig, error) { return decode[TaskProgressConfig](r) },
	PanelSplit:         func(r json.RawMessage) (PanelConfig, error) { return decode[SplitConfig](r) },
	PanelCanvas:        func(r json.RawMessage) (PanelConfig, error) { return decode[CanvasConfig](r) },
	PanelWasm:          func(r json.RawMessage) (PanelConfig, error) { return decode[WasmConfig](r) },
	PanelWebProxy:      func(r json.RawMessage) (PanelConfig, error) { return decode[WebProxyConfig](r) },
}

func decode[T PanelConfig](raw json.RawMessage) (PanelConfig, error) {
	var c T
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	return c, nil
}

func decodePanelConfig(t PanelType, raw json.RawMessage) (PanelConfig, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if dec, ok := panelConfigDecoders[t]; ok {
		return dec(raw)
	}
	return nil, fmt.Errorf("panel type %q accepts no config", t)
}

func (p *Panel) UnmarshalJSON(data []byte) error {
	type wire Panel
	type variantWire struct {
		Type        PanelType       `json:"panel"`
		Config      json.RawMessage `json:"config,omitempty"`
		VisibleWhen *Condition      `json:"visibleWhen,omitempty"`
	}
	aux := struct {
		*wire
		Config   json.RawMessage `json:"config,omitempty"`
		Variants []variantWire   `json:"variants,omitempty"`
	}{wire: (*wire)(p)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	cfg, err := decodePanelConfig(p.Type, aux.Config)
	if err != nil {
		return err
	}
	p.Config = cfg
	p.Variants = make([]PanelVariant, 0, len(aux.Variants))
	for _, v := range aux.Variants {
		cfg, err := decodePanelConfig(v.Type, v.Config)
		if err != nil {
			return err
		}
		p.Variants = append(p.Variants, PanelVariant{
			Type:        v.Type,
			Config:      cfg,
			VisibleWhen: v.VisibleWhen,
		})
	}
	return nil
}

func (a *Action) UnmarshalJSON(data []byte) error {
	type wire Action
	aux := struct {
		*wire
		Config json.RawMessage `json:"config,omitempty"`
	}{wire: (*wire)(a)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	cfg, err := decodePanelConfig(a.Panel, aux.Config)
	if err != nil {
		return err
	}
	a.Config = cfg
	return nil
}

func (a *ProjectedAction) UnmarshalJSON(data []byte) error {
	type wire ProjectedAction
	aux := struct {
		*wire
		Config json.RawMessage `json:"config,omitempty"`
	}{wire: (*wire)(a)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	cfg, err := decodePanelConfig(a.Panel, aux.Config)
	if err != nil {
		return err
	}
	a.Config = cfg
	return nil
}

func (o *OpenPanelEffect) UnmarshalJSON(data []byte) error {
	type wire OpenPanelEffect
	aux := struct {
		*wire
		Config json.RawMessage `json:"config,omitempty"`
	}{wire: (*wire)(o)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	cfg, err := decodePanelConfig(o.Panel, aux.Config)
	if err != nil {
		return err
	}
	o.Config = cfg
	return nil
}

// UnmarshalJSON is explicit because SplitPanel embeds Panel: without it the
// embedded Panel.UnmarshalJSON is promoted and consumes the whole object, so the
// outer Size/MinSize fields are never decoded.
func (s *SplitPanel) UnmarshalJSON(data []byte) error {
	if err := s.Panel.UnmarshalJSON(data); err != nil {
		return err
	}
	var aux struct {
		Size    int `json:"size,omitempty"`
		MinSize int `json:"minSize,omitempty"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.Size, s.MinSize = aux.Size, aux.MinSize
	return nil
}
