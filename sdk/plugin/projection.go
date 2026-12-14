package plugin

import "slices"

// Summary is the lightweight catalog entry the connection list needs.
type Summary struct {
	Name        string       `json:"name"`
	Title       string       `json:"title"`
	Icon        Icon         `json:"icon"`
	Category    CategoryInfo `json:"category"`
	Description string       `json:"description,omitempty"`
}

// ProjectedAgentProfile is the render-only view of agent connectivity.
type ProjectedAgentProfile struct {
	Modes    []string `json:"modes"`
	RiskNote string   `json:"riskNote,omitempty"`
}

// ProjectedAction is an action with permission/risk/input/method resolved from
// its route — the browser never sees the permission key or audit-event name.
type ProjectedAction struct {
	ID              string            `json:"id"`
	Label           string            `json:"label"`
	Icon            Icon              `json:"icon,omitzero"`
	RouteID         string            `json:"routeId"`
	Method          Method            `json:"method,omitempty"`
	Params          map[string]string `json:"params,omitempty"`
	Body            map[string]any    `json:"body,omitempty"`
	Risk            RiskLevel         `json:"risk"`
	Critical        bool              `json:"critical,omitempty"`
	CriticalWhen    *Condition        `json:"criticalWhen,omitempty"`
	Reversible      bool              `json:"reversible,omitempty"`
	RequiresConfirm bool              `json:"requiresConfirm"`
	ConfirmText     string            `json:"confirmText,omitempty"`
	ConfirmNotes    []ConfirmNote     `json:"confirmNotes,omitempty"`
	Target          string            `json:"target,omitempty"`
	ConfirmPhrase   string            `json:"confirmPhrase,omitempty"`
	Input           *Schema           `json:"input,omitempty"`
	OnSuccess       *ActionSuccess    `json:"onSuccess,omitempty"`
	Open            OpenTarget        `json:"open,omitempty"`
	Panel           PanelType         `json:"panel,omitempty"`
	Config          PanelConfig       `json:"config,omitempty"`
	EnabledWhen     *Condition        `json:"enabledWhen,omitempty"`
	VisibleWhen     *Condition        `json:"visibleWhen,omitempty"`
	IconOnly        bool              `json:"iconOnly,omitempty"`
	Group           string            `json:"group,omitempty"`
	Bulk            bool              `json:"bulk,omitempty"`
	Noun            *Noun             `json:"noun,omitempty"`
	Verb            string            `json:"verb,omitempty"`
	ConfirmTextOne  string            `json:"confirmTextOne,omitempty"`
	SuccessText     string            `json:"successText,omitempty"`
	PromptInput     bool              `json:"promptInput,omitempty"`
	Preview         *ActionPreview    `json:"preview,omitempty"`
	// ShowOnce lists the result paths the renderer shows once, from the route.
	ShowOnce []string `json:"showOnce,omitempty"`
}

// ProjectedRecording tells the browser which recording options a plugin offers
// for a class, without leaking the server-only stream binding (StreamIDs).
type ProjectedRecording struct {
	Class         RecordingClass    `json:"class"`
	Formats       []RecordingFormat `json:"formats"`
	Authoritative bool              `json:"authoritative"`
	InputCapture  bool              `json:"inputCapture"`
}

// Projection is the render-only contract served to the browser. It mirrors
// projection.ts PluginProjection and excludes handler funcs, raw mount paths,
// permission keys, audit-event names, and any server-only route internals.
type Projection struct {
	APIVersion          int                    `json:"apiVersion"`
	Name                string                 `json:"name"`
	Version             string                 `json:"version"`
	Title               string                 `json:"title"`
	Description         string                 `json:"description"`
	Icon                Icon                   `json:"icon"`
	Category            CategoryInfo           `json:"category"`
	Config              Schema                 `json:"config"`
	Capabilities        []Capability           `json:"capabilities"`
	CredentialKinds     []CredentialKindInfo   `json:"credentialKinds,omitempty"`
	SupportedTransports []Transport            `json:"supportedTransports"`
	Agent               *ProjectedAgentProfile `json:"agent,omitempty"`
	Layout              Layout                 `json:"layout"`
	Tabs                []Panel                `json:"tabs,omitempty"`
	Tree                []TreeGroup            `json:"tree,omitempty"`
	DefaultNode         string                 `json:"defaultNode,omitempty"`
	Resources           []ResourceType         `json:"resources,omitempty"`
	Actions             []ProjectedAction      `json:"actions,omitempty"`
	HeaderActions       []string               `json:"headerActions,omitempty"`
	Scope               []ScopeFilter          `json:"scope,omitempty"`
	Streams             []Stream               `json:"streams,omitempty"`
	Recording           []ProjectedRecording   `json:"recording,omitempty"`
	PanelConfigSchemas  PanelConfigSchemaMap   `json:"panelConfigSchemas,omitempty"`
	// PrivilegedRoutes are the write routes a panel save must have the user
	// confirm by typing a phrase, as a privileged action does.
	PrivilegedRoutes []string `json:"privilegedRoutes,omitempty"`
	// CriticalRoutes are the write routes the gateway holds for a typed
	// confirmation it derives itself; a panel save through one confirms in
	// the gateway's dialog, not with a phrase of its own.
	CriticalRoutes []string `json:"criticalRoutes,omitempty"`
}

// BuildProjection derives the browser projection from a validated manifest and
// its indexed routes. Actions resolve their risk/input/method from the route.
func BuildProjection(m Manifest, routes map[string]Route) Projection {
	p := Projection{
		APIVersion:          m.APIVersion,
		Name:                m.Name,
		Version:             m.Version,
		Title:               m.Title,
		Description:         m.Description,
		Icon:                m.Icon,
		Category:            pluginCategoryInfo(m.Category),
		Config:              m.Config,
		Capabilities:        nonNil(m.Capabilities),
		CredentialKinds:     nonNil(m.CredentialKinds),
		SupportedTransports: nonNil(m.SupportedTransports),
		Layout:              m.Layout,
		Tabs:                m.Tabs,
		Tree:                m.Tree,
		DefaultNode:         m.DefaultNode,
		Resources:           inheritSeverities(m.Resources),
		HeaderActions:       m.HeaderActions,
		Scope:               m.Scope,
		Streams:             m.Streams,
		PanelConfigSchemas:  PanelConfigSchemas(),
	}

	p.PrivilegedRoutes = privilegedWrites(routes)
	p.CriticalRoutes = criticalWrites(routes)

	if m.Agent != nil {
		p.Agent = &ProjectedAgentProfile{
			Modes:    []string{string(m.Agent.Proxy.Mode)},
			RiskNote: string(m.Agent.Proxy.Risk),
		}
	}

	if len(m.Recording) > 0 {
		p.Recording = make([]ProjectedRecording, 0, len(m.Recording))
		for _, c := range m.Recording {
			p.Recording = append(p.Recording, ProjectedRecording{
				Class:         c.Class,
				Formats:       c.Formats,
				Authoritative: c.Authoritative,
				InputCapture:  c.InputCapture,
			})
		}
	}

	if len(m.Actions) > 0 {
		p.Actions = make([]ProjectedAction, 0, len(m.Actions))
		for _, a := range m.Actions {
			pa := ProjectedAction{
				ID:              a.ID,
				Label:           a.Label,
				Icon:            a.Icon,
				RouteID:         a.RouteID,
				Params:          a.Params,
				Body:            a.Body,
				RequiresConfirm: a.Confirm,
				ConfirmText:     a.ConfirmText,
				ConfirmNotes:    a.ConfirmNotes,
				Target:          a.Target,
				ConfirmPhrase:   a.ConfirmPhrase,
				OnSuccess:       a.OnSuccess,
				Open:            a.Open,
				Panel:           a.Panel,
				Config:          a.Config,
				EnabledWhen:     a.EnabledWhen,
				VisibleWhen:     a.VisibleWhen,
				IconOnly:        a.IconOnly,
				Group:           a.Group,
				Bulk:            a.Bulk,
				Noun:            a.Noun,
				Verb:            a.Verb,
				ConfirmTextOne:  a.ConfirmTextOne,
				SuccessText:     a.SuccessText,
				PromptInput:     a.PromptInput,
				Preview:         a.Preview,
			}
			if rt, ok := routes[a.RouteID]; ok {
				pa.Method = rt.Method
				pa.Risk = rt.Risk
				if a.Risk.Rank() > rt.Risk.Rank() {
					pa.Risk = a.Risk
				}
				pa.Critical = rt.Critical
				pa.CriticalWhen = rt.CriticalWhen
				pa.Reversible = rt.Reversible
				// A route declaring an input without fields takes no body: the core
				// rejects any, and the renderer shows no form.
				if rt.Input.HasFields() {
					pa.Input = rt.Input
				}
				pa.ShowOnce = rt.ShowOnce
			}
			p.Actions = append(p.Actions, pa)
		}
	}
	return p
}

// nonNil returns an empty (non-nil) slice so the JSON encodes [] not null for
// fields the contract marks as required arrays.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func criticalWrites(routes map[string]Route) []string {
	var ids []string
	for id, rt := range routes {
		if (rt.Critical || rt.CriticalWhen != nil) && rt.Method != MethodGet && !rt.IsStream() {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func privilegedWrites(routes map[string]Route) []string {
	var ids []string
	for id, rt := range routes {
		if rt.Risk == RiskPrivileged && rt.Method != MethodGet && !rt.IsStream() {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}
