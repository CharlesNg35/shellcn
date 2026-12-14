package plugin

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// CurrentAPIVersion is the plugin contract version this core supports.
const CurrentAPIVersion = 2

var validMethods = map[Method]bool{
	MethodGet: true, MethodPost: true, MethodPut: true,
	MethodPatch: true, MethodDelete: true, MethodWS: true,
}

var pluginNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// Validate checks a manifest + its routes at registration, returning an
// aggregate of all actionable problems found (not just the first).
func Validate(m Manifest, routes []Route) error {
	return ValidateWithCredentialKinds(m, routes, mustCredentialKindSet(builtInCredentialKindCatalog))
}

// ValidateWithCredentialKinds checks a manifest against an existing credential
// catalog. Plugin-declared kinds are added to a local copy before credential_ref
// selectors are validated, so a plugin may use the kinds it declares.
func ValidateWithCredentialKinds(m Manifest, routes []Route, existing CredentialKindCatalog) error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}
	if existing == nil {
		existing = mustCredentialKindSet(builtInCredentialKindCatalog)
	}
	catalog, err := NewCredentialKindSet(credentialKindDefinitions(existing.CredentialKinds()))
	if err != nil {
		add("credential kind catalog is invalid: %v", err)
		catalog = mustCredentialKindSet(nil)
	}
	declaredCredentialKinds := map[CredentialKind]bool{}
	for _, info := range m.CredentialKinds {
		if err := catalog.add(info); err != nil {
			add("%v", err)
		}
		declaredCredentialKinds[normalizeCredentialKindInfo(info).Kind] = true
	}

	if m.APIVersion != CurrentAPIVersion {
		add("APIVersion %d unsupported (core supports %d)", m.APIVersion, CurrentAPIVersion)
	}
	if m.Name == "" {
		add("Name is required")
	} else if !pluginNamePattern.MatchString(m.Name) {
		add("Name %q is invalid; use lowercase letters, digits, underscores, or hyphens, starting with a letter", m.Name)
	}
	if m.Title == "" {
		add("Title is required")
	}
	if m.Category == "" {
		add("Category is required")
	} else if _, ok := CategoryLookup(m.Category); !ok {
		add("Category %q is not a built-in category", m.Category)
	}
	switch m.Layout {
	case LayoutTabs, LayoutSidebarTree, LayoutDashboard:
	case LayoutSingle:
		if len(m.Tabs) == 0 {
			add("Layout %q requires one panel in Tabs", m.Layout)
		}
	default:
		add("Layout %q is not a valid layout", m.Layout)
	}

	if len(m.SupportedTransports) == 0 {
		add("SupportedTransports must declare at least one transport")
	}
	for _, transport := range m.SupportedTransports {
		switch transport {
		case TransportDirect, TransportAgent:
		default:
			add("SupportedTransports contains unsupported transport %q", transport)
		}
	}
	if m.SupportsTransport(TransportAgent) && m.Agent == nil {
		add("AgentProfile is required when transport %q is declared", TransportAgent)
	}
	if !m.SupportsTransport(TransportAgent) && m.Agent != nil {
		add("AgentProfile declared but transport %q is not supported", TransportAgent)
	}
	validateAgentProfile(m.Agent, add)

	routesByID := validateRoutes(m.Name, routes, add)
	actionIDs := validateActions(m, routesByID, collectTabKeys(m), add)
	validateHeaderActions(m, actionIDs, add)
	validateDefaultNode(m, add)
	validateScope(m, routesByID, add)
	streamsByID := validateStreams(m, routesByID, add)
	validateLayout(m, routesByID, actionIDs, add)
	validateRecording(m, streamsByID, add)
	usedCredentialKinds := validateCredentialSelectors(m.Config, catalog, add)
	for kind := range declaredCredentialKinds {
		if !usedCredentialKinds[kind] {
			add("credential kind %q is declared but not used by any credential_ref selector", kind)
		}
	}

	validateSchemaShape("config", m.Config, add)
	validateProbes(m.Config, add)
	for _, rt := range routes {
		if rt.Input != nil {
			validateSchemaShape("route "+rt.ID+" input", *rt.Input, add)
			forEachField(*rt.Input, func(where string, f Field) {
				if f.Probe != nil {
					add("route %q input: field %q declares a probe; probes are only supported on connection config", rt.ID, where)
				}
			})
		}
	}

	return errors.Join(errs...)
}

func validateAgentProfile(agent *AgentProfile, add func(string, ...any)) {
	if agent == nil {
		return
	}
	switch agent.Proxy.Mode {
	case AgentTCP, AgentUDP, AgentUnix, AgentHTTP, AgentHostMonitor:
	default:
		add("AgentProfile proxy mode %q is not supported", agent.Proxy.Mode)
	}
	switch agent.Proxy.Mode {
	case AgentTCP, AgentUDP, AgentUnix:
		if !agent.Proxy.Forward && strings.TrimSpace(agent.Proxy.Address) == "" {
			add("AgentProfile proxy address is required for mode %q", agent.Proxy.Mode)
		}
	case AgentHTTP:
		if strings.TrimSpace(agent.Proxy.Address) == "" {
			add("AgentProfile proxy address is required for mode %q", agent.Proxy.Mode)
		}
	}
}

func validateCredentialSelectors(schema Schema, catalog CredentialKindCatalog, add func(string, ...any)) map[CredentialKind]bool {
	used := map[CredentialKind]bool{}
	for _, group := range schema.Groups {
		walkFields(group.Fields, func(field Field) {
			if field.Type != FieldCredentialRef {
				return
			}
			if field.Credential == nil {
				add("credential_ref field %q is missing Credential selector", field.Key)
				return
			}
			kind := field.Credential.Kind
			if kind == "" {
				add("credential_ref field %q declares no accepted credential kind", field.Key)
				return
			}
			used[kind] = true
			if _, ok := catalog.CredentialKindLookup(kind); !ok {
				add("credential_ref field %q declares unknown credential kind %q", field.Key, kind)
			}
		})
	}
	return used
}

// validateTableLayout checks a table layout lays out objects whose fields
// each fit one cell.
func validateTableLayout(ctx, where string, f Field, add func(string, ...any)) {
	switch f.Layout {
	case "":
		return
	case FieldLayoutTable:
	default:
		add("%s: field %q has unknown layout %q", ctx, where, f.Layout)
		return
	}
	if f.Item.Type != FieldObject {
		add("%s: table layout on %q needs object items", ctx, where)
		return
	}
	for _, sub := range f.Item.Fields {
		if !tableCellTypes[sub.Type] {
			add("%s: table layout on %q cannot show %q field %q in a cell", ctx, where, sub.Type, sub.Key)
		}
	}
}

// validateSchemaShape checks composite (object/array) field wiring.
func validateSchemaShape(ctx string, schema Schema, add func(string, ...any)) {
	var check func(prefix string, fields []Field)
	check = func(prefix string, fields []Field) {
		seen := map[string]bool{}
		for _, f := range fields {
			where := prefix + "." + f.Key
			if seen[f.Key] {
				add("%s: duplicate field key %q", ctx, where)
			}
			seen[f.Key] = true
			validateFieldRules(ctx, where, f, add)
			if f.Layout != "" && f.Type != FieldArray {
				add("%s: layout %q on %q field %q needs an array field", ctx, f.Layout, f.Type, where)
			}
			switch f.Type {
			case FieldObject:
				if len(f.Fields) == 0 {
					add("%s: object field %q declares no fields", ctx, where)
				}
				check(where, f.Fields)
			case FieldArray:
				if f.Item == nil {
					add("%s: array field %q declares no item", ctx, where)
					continue
				}
				if f.MaxItems != 0 && f.MinItems > f.MaxItems {
					add("%s: array field %q has minItems > maxItems", ctx, where)
				}
				validateTableLayout(ctx, where, f, add)
				check(where+"[]", []Field{*f.Item})
			case FieldMap:
				if f.Item == nil {
					add("%s: map field %q declares no value item", ctx, where)
					continue
				}
				check(where+"{}", []Field{*f.Item})
			default:
				if len(f.Fields) > 0 || f.Item != nil {
					add("%s: field %q is %q but declares composite sub-fields", ctx, where, f.Type)
				}
			}
		}
	}
	for _, group := range schema.Groups {
		check(group.Name, group.Fields)
	}
}

// validateRoutes checks route shape and returns the set of route ids.
func validateRoutes(pluginName string, routes []Route, add func(string, ...any)) map[string]Route {
	ids := make(map[string]Route, len(routes))
	routePrefix := pluginName + "."
	for _, rt := range routes {
		if rt.ID == "" {
			add("a route is missing an ID")
			continue
		}
		if pluginName != "" && !strings.HasPrefix(rt.ID, routePrefix) {
			add("route %q must be namespaced under plugin %q (expected prefix %q)", rt.ID, pluginName, routePrefix)
		}
		if _, exists := ids[rt.ID]; exists {
			add("duplicate route ID %q", rt.ID)
		}
		ids[rt.ID] = rt

		if !validMethods[rt.Method] {
			add("route %q has invalid method %q", rt.ID, rt.Method)
		}
		if rt.Permission == "" {
			add("route %q is missing a Permission", rt.ID)
		}
		if rt.Risk.Rank() == 0 {
			add("route %q has invalid risk %q", rt.ID, rt.Risk)
		}
		if rt.Critical && rt.Risk != RiskDestructive {
			add("route %q is critical but its risk is %q; only destructive routes can be critical", rt.ID, rt.Risk)
		}
		if rt.Method == MethodWS && (rt.Critical || rt.CriticalWhen != nil) {
			add("WS route %q cannot be critical: a stream cannot carry the typed confirmation", rt.ID)
		}
		validateConfirmTarget(rt, add)
		validateCriticalWhen(rt, add)
		validateRedaction(rt, add)
		if rt.Method == MethodWS {
			if rt.Stream == nil {
				add("WS route %q is missing a Stream handler", rt.ID)
			}
		} else if rt.Handle == nil {
			add("route %q is missing a Handle func", rt.ID)
		}
	}
	return ids
}

// validateActions checks action ids are unique and reference existing routes.
func validateActions(m Manifest, routes map[string]Route, tabs map[string]bool, add func(string, ...any)) map[string]bool {
	ids := make(map[string]bool, len(m.Actions))
	for _, a := range m.Actions {
		if a.ID == "" {
			add("an action is missing an ID")
			continue
		}
		if ids[a.ID] {
			add("duplicate action ID %q", a.ID)
		}
		ids[a.ID] = true
		if a.Label == "" {
			add("action %q is missing a Label", a.ID)
		}
		validateConfirmTemplates(a, routes, add)
		validateConfirmNotes(a, routes, add)
		if a.Noun != nil && (a.Noun.One == "" || a.Noun.Other == "") {
			add("action %q noun needs both its one and other forms", a.ID)
		}
		if a.Verb != "" && a.Noun == nil {
			add("action %q verb needs a noun", a.ID)
		}
		if a.ConfirmTextOne != "" && (a.Noun == nil || a.ConfirmText == "") {
			add("action %q confirmTextOne needs a noun and a confirmText", a.ID)
		}
		if a.RouteID == "" {
			add("action %q is missing a RouteID", a.ID)
		} else if rt, ok := routes[a.RouteID]; !ok {
			add("action %q references unknown route %q", a.ID, a.RouteID)
		} else if a.Risk != "" && a.Risk.Rank() == 0 {
			add("action %q has invalid risk %q", a.ID, a.Risk)
		} else if a.Risk != "" && a.Risk.Rank() < rt.Risk.Rank() {
			add("action %q risk %q is below its route's %q; an action may only raise the risk", a.ID, a.Risk, rt.Risk)
		}
		if a.OnSuccess != nil && a.OnSuccess.SelectTab != "" && !tabs[a.OnSuccess.SelectTab] {
			add("action %q onSuccess.selectTab references unknown tab %q", a.ID, a.OnSuccess.SelectTab)
		}
		if a.OnSuccess != nil && a.OnSuccess.Navigate != "" && a.OnSuccess.Navigate != NavigateList {
			add("action %q onSuccess.navigate %q is not a known target", a.ID, a.OnSuccess.Navigate)
		}
		if a.OnSuccess != nil {
			for i, effect := range a.OnSuccess.Effects {
				switch effect.Type {
				case ActionEffectTerminalInput:
					input := effect.TerminalInput
					if input == nil {
						add("action %q onSuccess.effects[%d].terminalInput is required", a.ID, i)
						continue
					}
					if input.Tab != "" && !tabs[input.Tab] {
						add("action %q onSuccess.effects[%d].terminalInput.tab references unknown tab %q", a.ID, i, input.Tab)
					}
					if input.Text == "" && input.ResultField == "" {
						add("action %q onSuccess.effects[%d].terminalInput requires text or resultField", a.ID, i)
					}
				case ActionEffectOpenPanel:
					op := effect.OpenPanel
					if op == nil {
						add("action %q onSuccess.effects[%d].openPanel is required", a.ID, i)
						continue
					}
					if op.Open != OpenDock && op.Open != OpenDialog {
						add("action %q onSuccess.effects[%d].openPanel.open must be dock or dialog", a.ID, i)
					}
					if op.Panel == "" {
						add("action %q onSuccess.effects[%d].openPanel declares no panel type", a.ID, i)
					}
				default:
					add("action %q onSuccess.effects[%d].type %q is not known", a.ID, i, effect.Type)
				}
			}
		}
		if (a.Open == OpenDock || a.Open == OpenDialog) && a.Panel == "" {
			add("action %q opens a panel (%s) but declares no panel type", a.ID, a.Open)
		}
		if a.PromptInput {
			if a.Open != OpenDock && a.Open != OpenDialog {
				add("action %q prompts for input but opens no panel", a.ID)
			} else if rt, ok := routes[a.RouteID]; ok && rt.Input == nil {
				add("action %q prompts for input but route %q declares none", a.ID, a.RouteID)
			}
		}
		if pv := a.Preview; pv != nil {
			rt, ok := routes[pv.Source.RouteID]
			switch {
			case !ok:
				add("action %q preview route %q is not declared", a.ID, pv.Source.RouteID)
			case rt.Method != MethodGet || rt.Risk != RiskSafe:
				add("action %q preview route %q must be a safe GET", a.ID, pv.Source.RouteID)
			}
			if a.Noun == nil {
				add("action %q preview needs a noun to count what it lists", a.ID)
			}
			if !a.Confirm && !routes[a.RouteID].Critical {
				add("action %q preview needs a confirm to show it in", a.ID)
			}
			if rt, ok := routes[a.RouteID]; ok && (rt.Input != nil || rt.Method == MethodGet) {
				add("action %q preview posts the listed ids, so route %q must be a non-GET with no input", a.ID, a.RouteID)
			}
		}
	}
	return ids
}

// validateDefaultNode checks the landing node is one of the tree groups.
func validateDefaultNode(m Manifest, add func(string, ...any)) {
	if m.DefaultNode == "" {
		return
	}
	for _, g := range m.Tree {
		if g.Key == m.DefaultNode {
			return
		}
	}
	add("default node %q is not a tree group", m.DefaultNode)
}

// validateHeaderActions checks the header references existing actions.
func validateHeaderActions(m Manifest, actionIDs map[string]bool, add func(string, ...any)) {
	for _, id := range m.HeaderActions {
		if !actionIDs[id] {
			add("headerAction %q references unknown action", id)
		}
	}
}

// validateScope checks each scope filter is well-formed: unique param, a label,
// a resolvable optionsSource, choices where the control needs them, and the
// separator a multiselect's handler will split on.
func validateScope(m Manifest, routes map[string]Route, add func(string, ...any)) {
	seen := make(map[string]bool, len(m.Scope))
	for _, s := range m.Scope {
		if s.Param == "" {
			add("a scope filter is missing a param")
			continue
		}
		if seen[s.Param] {
			add("duplicate scope filter param %q", s.Param)
		}
		seen[s.Param] = true
		if s.Label == "" {
			add("scope filter %q is missing a label", s.Param)
		}
		if s.OptionsSource != nil {
			if _, ok := routes[s.OptionsSource.RouteID]; !ok {
				add("scope filter %q optionsSource references unknown route %q", s.Param, s.OptionsSource.RouteID)
			}
		}
		if s.WatchSource != nil {
			rt, ok := routes[s.WatchSource.RouteID]
			if !ok {
				add("scope filter %q watchSource references unknown route %q", s.Param, s.WatchSource.RouteID)
			} else if rt.Method != MethodWS {
				add("scope filter %q watchSource route %q must use WS", s.Param, s.WatchSource.RouteID)
			}
		}
		hasChoices := len(s.Options) > 0 || s.OptionsSource != nil
		switch s.Control {
		case "", ScopeSelect:
			if !hasChoices {
				add("scope filter %q has no choices (set options or optionsSource)", s.Param)
			}
		case ScopeSearch:
			if s.Multiple {
				add("scope filter %q is a search but declares multiple", s.Param)
			}
			// free text — needs no choices.
		case ScopeToggle:
			if s.Multiple {
				add("scope filter %q is a toggle but declares multiple", s.Param)
			}
			if s.AllowCustom {
				add("scope filter %q is a toggle but allows custom values", s.Param)
			}
			if len(s.Options) == 0 {
				add("scope filter %q is a toggle but declares no option for its on-value", s.Param)
			}
		case ScopeAutoComplete:
			if !hasChoices && !s.AllowCustom {
				add("scope filter %q has no choices (set options or optionsSource)", s.Param)
			}
		default:
			add("scope filter %q has invalid control %q", s.Param, s.Control)
		}
	}
}

func collectTabKeys(m Manifest) map[string]bool {
	keys := map[string]bool{}
	for _, tab := range m.Tabs {
		if tab.Key != "" {
			keys[tab.Key] = true
		}
	}
	for _, res := range m.Resources {
		for _, tab := range res.Detail.Tabs {
			if tab.Key != "" {
				keys[tab.Key] = true
			}
		}
	}
	return keys
}

// validateStreams checks stream ids reference existing WS routes and returns the
// declared streams indexed by id (for recording validation).
func validateStreams(m Manifest, routes map[string]Route, add func(string, ...any)) map[string]Stream {
	seen := make(map[string]Stream, len(m.Streams))
	for _, s := range m.Streams {
		if s.ID == "" {
			add("a stream is missing an ID")
			continue
		}
		if _, dup := seen[s.ID]; dup {
			add("duplicate stream ID %q", s.ID)
		}
		seen[s.ID] = s
		switch {
		case s.RouteID == "":
			add("stream %q is missing a RouteID", s.ID)
		case routes[s.RouteID].ID == "":
			add("stream %q references unknown route %q", s.ID, s.RouteID)
		case routes[s.RouteID].Method != MethodWS:
			add("stream %q references non-WS route %q", s.ID, s.RouteID)
		}
	}
	return seen
}

// validateRecording checks recording declarations: known classes (no dupes),
// class/format compatibility, and that StreamIDs reference declared streams whose
// kind matches the class. It rejects shapes that could enable unsupported
// recording, but never asserts a default policy (recording stays off by default).
func validateRecording(m Manifest, streams map[string]Stream, add func(string, ...any)) {
	seenClass := map[RecordingClass]bool{}
	for _, c := range m.Recording {
		switch c.Class {
		case RecordingTerminal, RecordingDesktop:
		default:
			add("recording capability has invalid class %q", c.Class)
			continue
		}
		if seenClass[c.Class] {
			add("duplicate recording class %q", c.Class)
		}
		seenClass[c.Class] = true

		if len(c.Formats) == 0 {
			add("recording class %q declares no formats", c.Class)
		}
		if len(c.StreamIDs) == 0 {
			add("recording class %q declares no streams", c.Class)
		}
		for _, f := range c.Formats {
			if !recordingFormatValidForClass(c.Class, f) {
				add("recording class %q does not support format %q", c.Class, f)
			}
		}

		wantKind := streamKindForClass(c.Class)
		for _, id := range c.StreamIDs {
			s, ok := streams[id]
			if !ok {
				add("recording class %q references unknown stream %q", c.Class, id)
				continue
			}
			if s.Kind != wantKind {
				add("recording class %q references stream %q with incompatible kind %q", c.Class, id, s.Kind)
			}
		}
	}
}

func recordingFormatValidForClass(class RecordingClass, f RecordingFormat) bool {
	switch class {
	case RecordingTerminal:
		return terminalFormats[f]
	case RecordingDesktop:
		return desktopFormats[f]
	default:
		return false
	}
}

func streamKindForClass(class RecordingClass) StreamKind {
	if class == RecordingDesktop {
		return StreamDesktop
	}
	return StreamTerminal
}

// validateLayout checks every DataSource RouteID and ActionID reference resolves.
func validateLayout(m Manifest, routes map[string]Route, actionIDs map[string]bool, add func(string, ...any)) {
	// Only an action shows a show-once secret, in its own dialog; a panel
	// reading or submitting to such a route would render it like any result.
	showOnce := func(ctx, routeID string, rt Route) {
		if len(rt.ShowOnce) > 0 {
			add("%s references route %q, which shows a secret once; only an action may run it", ctx, routeID)
		}
	}
	checkDataSource := func(ctx string, ds DataSource) (Route, bool) {
		if ds.RouteID == "" {
			add("%s is missing a RouteID", ctx)
			return Route{}, false
		}
		rt, ok := routes[ds.RouteID]
		if !ok {
			add("%s references unknown route %q", ctx, ds.RouteID)
			return Route{}, false
		}
		if ds.Method != "" && ds.Method != rt.Method {
			add("%s declares method %q but route %q uses %q", ctx, ds.Method, ds.RouteID, rt.Method)
		}
		if ds.Synced && rt.Method != MethodWS {
			add("%s declares Synced but route %q is not a WS stream", ctx, ds.RouteID)
		}
		showOnce(ctx, ds.RouteID, rt)
		return rt, true
	}
	checkReadSource := func(ctx string, ds DataSource) {
		rt, ok := checkDataSource(ctx, ds)
		if !ok {
			return
		}
		if rt.Method != MethodGet {
			add("%s references route %q with invalid read method %q", ctx, ds.RouteID, rt.Method)
		}
	}
	checkWriteSource := func(ctx string, ds DataSource) {
		rt, ok := checkDataSource(ctx, ds)
		if !ok {
			return
		}
		if rt.Method == MethodGet || rt.Method == MethodWS {
			add("%s references route %q with invalid write method %q", ctx, ds.RouteID, rt.Method)
		}
	}
	checkRouteID := func(ctx string, routeID string) {
		if routeID == "" {
			return
		}
		rt, ok := routes[routeID]
		if !ok {
			add("%s references unknown route %q", ctx, routeID)
			return
		}
		showOnce(ctx, routeID, rt)
	}
	// A download is fetched by a plain navigation, which cannot carry the
	// typed confirmation, so a critical route cannot be one.
	checkDownloadRouteID := func(ctx string, routeID string) {
		checkRouteID(ctx, routeID)
		if rt, ok := routes[routeID]; ok && (rt.Critical || rt.CriticalWhen != nil) {
			add("%s references critical route %q: a download cannot carry the typed confirmation; make the critical step an action that prepares the file, and download it from a route that is not critical", ctx, routeID)
		}
	}
	checkWriteRouteID := func(ctx string, routeID string) {
		if routeID == "" {
			return
		}
		rt, ok := routes[routeID]
		if !ok {
			add("%s references unknown route %q", ctx, routeID)
			return
		}
		if rt.Method == MethodGet || rt.Method == MethodWS {
			add("%s references route %q with invalid write method %q", ctx, routeID, rt.Method)
		}
		showOnce(ctx, routeID, rt)
	}
	checkMultipartRouteID := func(ctx string, routeID string) {
		if routeID == "" {
			return
		}
		rt, ok := routes[routeID]
		if !ok {
			add("%s references unknown route %q", ctx, routeID)
			return
		}
		if rt.Method == MethodGet || rt.Method == MethodWS {
			add("%s references route %q with invalid upload method %q", ctx, routeID, rt.Method)
		}
		showOnce(ctx, routeID, rt)
		if rt.Input == nil || !rt.Input.HasFileField() {
			add("%s references route %q without a file input schema", ctx, routeID)
		}
	}
	checkStreamSource := func(ctx string, ds *DataSource) {
		if ds == nil {
			add("%s is missing a source", ctx)
			return
		}
		rt, ok := checkDataSource(ctx, *ds)
		if !ok {
			return
		}
		if rt.Method != MethodWS {
			add("%s references route %q with invalid stream method %q", ctx, ds.RouteID, rt.Method)
		}
	}
	checkPanelSource := func(ctx string, panel PanelType, ds *DataSource) {
		switch panel {
		case PanelTerminal, PanelLogStream, PanelMetrics, PanelQueryEditor, PanelRemoteDesktop, PanelTaskProgress, PanelCanvas:
			checkStreamSource(ctx, ds)
		default:
			if ds != nil {
				checkReadSource(ctx, *ds)
			}
		}
	}
	checkActionIDs := func(ctx string, ids []string) {
		for _, id := range ids {
			if !actionIDs[id] {
				add("%s references unknown action %q", ctx, id)
			}
		}
	}
	checkBridgeRoute := func(ctx string, route WasmBridgeRoute) {
		checkRouteID(ctx, route.RouteID)
		if rt, ok := routes[route.RouteID]; ok {
			if rt.Method == MethodWS {
				add("%s references stream route %q", ctx, route.RouteID)
			}
			if route.Method != "" && route.Method != rt.Method {
				add("%s declares method %q but route %q uses %q", ctx, route.Method, route.RouteID, rt.Method)
			}
		}
		if route.Method == MethodWS {
			add("%s method cannot be WS", ctx)
		}
	}
	// checkConfig/checkPanel collapse the otherwise-repeated 11-argument call (a
	// variant inherits the panel's source). ctx strings match the originals so
	// error messages are unchanged.
	checkConfig := func(ctx string, config PanelConfig) {
		checkPanelConfigRoutes(ctx, config, checkReadSource, checkWriteSource, checkRouteID, checkWriteRouteID, checkMultipartRouteID, checkDownloadRouteID, checkStreamSource, checkPanelSource, checkActionIDs, checkBridgeRoute, add)
	}
	checkPanel := func(ctx string, p Panel) {
		checkPanelSource(ctx+" source", p.Type, p.Source)
		checkConfig(ctx, p.Config)
		checkRedactedFields(ctx, p, routes, add)
		checkRedactedSource(ctx, p.Type, p.Config, p.Source, routes, add)
		for i, variant := range p.Variants {
			checkRedactedSource(fmt.Sprintf("%s variants[%d]", ctx, i), variant.Type, variant.Config, p.Source, routes, add)
		}
		for i, variant := range p.Variants {
			checkPanelSource(fmt.Sprintf("%s variants[%d] source", ctx, i), variant.Type, p.Source)
			checkConfig(fmt.Sprintf("%s variants[%d]", ctx, i), variant.Config)
		}
	}
	checkTabs := func(ctx string, tabs []Panel) {
		for _, t := range tabs {
			checkPanel(fmt.Sprintf("%s tab %q", ctx, t.Key), t)
		}
	}

	checkTabs("connection", m.Tabs)
	checkActionRedaction(m.Actions, routes, add)
	for _, action := range m.Actions {
		for i, effect := range action.OnSuccess.effects() {
			if effect.Type != ActionEffectOpenPanel || effect.OpenPanel == nil {
				continue
			}
			ctx := fmt.Sprintf("action %q onSuccess.effects[%d].openPanel", action.ID, i)
			checkPanelSource(ctx+" source", effect.OpenPanel.Panel, effect.OpenPanel.Source)
			checkConfig(ctx, effect.OpenPanel.Config)
		}
		if action.Panel == "" || (action.Open != OpenDock && action.Open != OpenDialog) {
			continue
		}
		checkConfig(fmt.Sprintf("action %q panel", action.ID), action.Config)
	}
	resourceKinds := map[string]bool{}
	for _, rt := range m.Resources {
		resourceKinds[rt.Kind] = true
	}
	for _, g := range m.Tree {
		// A group is either expandable (declares a children Source) or a leaf
		// (opens its ResourceKind list or Ref detail directly).
		switch {
		case g.Source.RouteID != "":
			checkReadSource(fmt.Sprintf("tree group %q source", g.Key), g.Source)
		case g.ResourceKind == "" && g.Ref == nil:
			add("tree group %q must declare a source, resourceKind, or ref", g.Key)
		}
		if g.ResourceKind != "" && !resourceKinds[g.ResourceKind] {
			add("tree group %q references unknown resource kind %q", g.Key, g.ResourceKind)
		}
		if g.Ref != nil && g.Ref.Kind != "" && !resourceKinds[g.Ref.Kind] {
			add("tree group %q ref references unknown resource kind %q", g.Key, g.Ref.Kind)
		}
	}
	for _, rt := range m.Resources {
		checkReadSource(fmt.Sprintf("resource %q list", rt.Kind), rt.List)
		if rt.Watch != nil {
			checkStreamSource(fmt.Sprintf("resource %q watch", rt.Kind), rt.Watch)
		}
		if rt.ColumnsSource != nil {
			checkReadSource(fmt.Sprintf("resource %q columnsSource", rt.Kind), *rt.ColumnsSource)
		}
		checkRevealColumns(fmt.Sprintf("resource %q", rt.Kind), rt.Columns, routes, add)
		for _, col := range rt.Columns {
			checkBoolLabels(fmt.Sprintf("resource %q", rt.Kind), col, add)
		}
		checkActionIDs(fmt.Sprintf("resource %q toolbar", rt.Kind), rt.Actions.Toolbar)
		checkActionIDs(fmt.Sprintf("resource %q row", rt.Kind), rt.Actions.Row)
		checkActionIDs(fmt.Sprintf("resource %q detail", rt.Kind), rt.Actions.Detail)
		// Selectable without Row actions = checkboxes that can never trigger an
		// action (dead selection). Row implies selectable, so Selectable is only
		// meaningful with Row — otherwise it is a bug.
		if rt.Actions.Selectable && len(rt.Actions.Row) == 0 {
			add("resource %q is Selectable but declares no Row actions (dead selection)", rt.Kind)
		}
		if rt.Detail.DefaultTab != "" {
			found := false
			for _, tab := range rt.Detail.Tabs {
				if tab.Key == rt.Detail.DefaultTab {
					found = true
					break
				}
			}
			if !found {
				add("resource %q detail defaultTab references unknown tab %q", rt.Kind, rt.Detail.DefaultTab)
			}
		}
		checkTabs(fmt.Sprintf("resource %q detail", rt.Kind), rt.Detail.Tabs)
	}
}

// checkRedactedFields requires every redacted object-detail field to be
// masked by its source route, so the value never reaches the browser, and its
// reveal route to be a GET route.
func checkRedactedFields(ctx string, p Panel, routes map[string]Route, add func(string, ...any)) {
	if table, ok := p.Config.(TableConfig); ok {
		checkRevealColumns(ctx, table.Columns, routes, add)
	}
	cfg, ok := p.Config.(ObjectDetailConfig)
	if !ok {
		return
	}
	for _, section := range cfg.Sections {
		for _, f := range section.Fields {
			if f.Reveal != "" {
				if rt, ok := routes[f.Reveal]; !ok || !rt.RevealsSecret {
					add("%s field %q reveal must reference a route marked RevealsSecret", ctx, f.Key)
				}
			}
			if !f.Redacted {
				continue
			}
			if cfg.Watch != nil {
				add("%s field %q is redacted but the panel watches a stream, which cannot be redacted", ctx, f.Key)
			}
			if p.Source == nil || !routes[p.Source.RouteID].Redaction().alwaysCovers(f.Key) {
				add("%s field %q is redacted but its source route does not always redact it (a Redact path; a RedactWhen rule may leave it in clear)", ctx, f.Key)
			}
		}
	}
}

// checkRevealColumns requires a column's reveal route to be a RevealsSecret
// route, and the column to be one the backend masks.
func checkRevealColumns(ctx string, cols []Column, routes map[string]Route, add func(string, ...any)) {
	for _, col := range cols {
		if col.Reveal == "" {
			if len(col.RevealParams) > 0 {
				add("%s column %q has revealParams but no reveal route", ctx, col.Key)
			}
			continue
		}
		if rt, ok := routes[col.Reveal]; !ok || !rt.RevealsSecret {
			add("%s column %q reveal must reference a route marked RevealsSecret", ctx, col.Key)
		}
		if !col.Redacted {
			add("%s column %q has a reveal route but is not redacted", ctx, col.Key)
		}
	}
}

func validateWriteConfigMethod(ctx string, method Method, add func(string, ...any)) {
	if method == "" {
		return
	}
	switch method {
	case MethodPost, MethodPut, MethodPatch, MethodDelete:
	default:
		add("%s has invalid write method %q", ctx, method)
	}
}

func checkSaveFeedback(ctx string, toast *SaveToast, dismiss SaveDismiss, add func(string, ...any)) {
	switch dismiss {
	case SaveDismissNone, SaveDismissClose:
	default:
		add("%s saveDismiss %q is not a known value", ctx, dismiss)
	}
	if toast == nil || toast.Severity == "" {
		return
	}
	switch toast.Severity {
	case SeverityInfo, SeveritySuccess, SeverityWarn, SeverityDanger, SeveritySecondary:
	default:
		add("%s saveToast.severity %q is not a known severity", ctx, toast.Severity)
	}
}

// checkPanelConfigRoutes validates the route/action IDs a typed panel config
// references by switching on the concrete config — no string-key introspection.
func checkPanelConfigRoutes(
	ctx string,
	config PanelConfig,
	checkReadSource func(string, DataSource),
	checkWriteSource func(string, DataSource),
	checkRouteID func(string, string),
	checkWriteRouteID func(string, string),
	checkMultipartRouteID func(string, string),
	checkDownloadRouteID func(string, string),
	checkStreamSource func(string, *DataSource),
	checkPanelSource func(string, PanelType, *DataSource),
	checkActionIDs func(string, []string),
	checkBridgeRoute func(string, WasmBridgeRoute),
	add func(string, ...any),
) {
	// recursePanel checks a nested panel (dashboard cell, split child) and its
	// variants, threading the same checkers through the recursion.
	recurseConfig := func(ctx string, cfg PanelConfig) {
		checkPanelConfigRoutes(ctx, cfg, checkReadSource, checkWriteSource, checkRouteID, checkWriteRouteID, checkMultipartRouteID, checkDownloadRouteID, checkStreamSource, checkPanelSource, checkActionIDs, checkBridgeRoute, add)
	}
	recursePanel := func(ctx string, p Panel) {
		if p.Type == "" {
			add("%s is missing a panel type", ctx)
		}
		checkPanelSource(ctx+" source", p.Type, p.Source)
		recurseConfig(ctx, p.Config)
		for i, variant := range p.Variants {
			checkPanelSource(fmt.Sprintf("%s variants[%d] source", ctx, i), variant.Type, p.Source)
			recurseConfig(fmt.Sprintf("%s variants[%d]", ctx, i), variant.Config)
		}
	}
	switch c := config.(type) {
	case TableConfig:
		validateTableConfig(ctx, c, add)
		if c.ColumnsSource != nil {
			checkReadSource(ctx+" columnsSource", *c.ColumnsSource)
		}
		if c.Watch != nil {
			checkStreamSource(ctx+" watch", c.Watch)
		}
		if c.Insert != nil {
			checkWriteSource(ctx+" insert", *c.Insert)
		}
		if c.Update != nil {
			checkWriteSource(ctx+" update", *c.Update)
		}
		if c.Delete != nil {
			checkWriteSource(ctx+" delete", *c.Delete)
		}
		checkActionIDs(ctx+" actionIds", c.ActionIDs)
		checkActionIDs(ctx+" rowActionIds", c.RowActionIDs)
		checkActionIDs(ctx+" menuActionIds", c.MenuActionIDs)
		checkActionIDs(ctx+" inlineActionIds", c.InlineActionIDs)
		if len(c.InlineActionIDs) > MaxInlineActions {
			add("%s inlineActionIds: at most %d", ctx, MaxInlineActions)
		}
	case FileBrowserConfig:
		checkRouteID(ctx+" routes.read", c.Routes.Read)
		checkDownloadRouteID(ctx+" routes.download", c.Routes.Download)
		checkWriteRouteID(ctx+" routes.write", c.Routes.Write)
		checkMultipartRouteID(ctx+" upload.routeId", c.Upload.RouteID)
		if c.Upload.RouteID != "" && (c.Upload.MaxBytes <= 0 || c.Upload.MaxBytes > MaxUploadBytes) {
			add("%s upload.maxBytes must be between 1 and %d", ctx, MaxUploadBytes)
		}
		checkWriteRouteID(ctx+" routes.mkdir", c.Routes.Mkdir)
		checkWriteRouteID(ctx+" routes.rename", c.Routes.Rename)
		checkWriteRouteID(ctx+" routes.delete", c.Routes.Delete)
		checkWriteRouteID(ctx+" routes.move", c.Routes.Move)
		checkWriteRouteID(ctx+" routes.copy", c.Routes.Copy)
		checkWriteRouteID(ctx+" routes.chmod", c.Routes.Chmod)
		checkWriteRouteID(ctx+" routes.chown", c.Routes.Chown)
		checkRouteID(ctx+" routes.archive", c.Routes.Archive)
		for _, r := range [][2]string{{"search", c.Routes.Search}, {"details", c.Routes.Details}, {"link", c.Routes.Link}} {
			if r[1] != "" {
				checkReadSource(ctx+" routes."+r[0], DataSource{RouteID: r[1]})
			}
		}
		checkStreamControls(ctx, c.Controls, checkReadSource, add)
	case FormPanelConfig:
		checkWriteRouteID(ctx+" submitRouteId", c.SubmitRouteID)
		validateWriteConfigMethod(ctx+" submitMethod", c.SubmitMethod, add)
		checkSaveFeedback(ctx, c.SaveToast, c.SaveDismiss, add)
	case CodeEditorConfig:
		checkWriteRouteID(ctx+" saveRouteId", c.SaveRouteID)
		validateWriteConfigMethod(ctx+" saveMethod", c.SaveMethod, add)
		if c.Watch != nil {
			checkStreamSource(ctx+" watch", c.Watch)
		}
		checkSaveFeedback(ctx, c.SaveToast, c.SaveDismiss, add)
		if c.OriginalKey != "" {
			contentKey := c.SaveBodyKey
			if contentKey == "" {
				contentKey = "content"
			}
			if c.OriginalKey == contentKey || c.OriginalKey == "force" || c.OriginalKey == c.DryRunKey {
				add("%s originalKey %q collides with another save body key", ctx, c.OriginalKey)
			}
		}
	case LogStreamConfig:
		checkStreamControls(ctx, c.Controls, checkReadSource, add)
	case TerminalConfig:
		checkStreamControls(ctx, c.Controls, checkReadSource, add)
		if c.Shell != "" && c.Shell != TerminalShellPOSIX {
			add("%s shell %q is not %q", ctx, c.Shell, TerminalShellPOSIX)
		}
		if c.MaxPanes < 0 || c.MaxPanes > MaxTerminalPanes {
			add("%s maxPanes must be between 0 and %d", ctx, MaxTerminalPanes)
		}
		if c.Snippets != nil {
			if c.Snippets.ListRouteID == "" {
				add("%s snippets.listRouteId is required", ctx)
			} else {
				checkReadSource(ctx+" snippets.listRouteId", DataSource{RouteID: c.Snippets.ListRouteID})
			}
			checkWriteRouteID(ctx+" snippets.runRouteId", c.Snippets.RunRouteID)
		}
	case ObjectDetailConfig:
		if c.Watch != nil {
			checkStreamSource(ctx+" watch", c.Watch)
		}
		for i, sec := range c.Sections {
			switch sec.Layout {
			case "", SectionList, SectionStats, SectionFacts:
			default:
				add("%s section[%d] layout %q is not list, stats or facts", ctx, i, sec.Layout)
			}
			checkUsageThresholds(ctx, sec.Fields, add)
			for _, f := range sec.Fields {
				if f.Precision != nil && (*f.Precision < 0 || *f.Precision > 6) {
					add("%s field %q precision %d is outside 0..6", ctx, f.Key, *f.Precision)
				}
			}
		}
	case MetricsConfig:
		for _, g := range c.Gauges {
			checkThresholds(ctx+" gauge "+g.Key, g.WarnAt, g.CriticalAt, g.LowerIsWorse, add)
		}
		for _, sr := range c.Series {
			checkThresholds(ctx+" series "+sr.Key, sr.WarnAt, sr.CriticalAt, sr.LowerIsWorse, add)
			if sr.ThresholdOf == "" {
				continue
			}
			if sr.ThresholdOf == sr.Key {
				add("%s series %q thresholdOf names the series itself", ctx, sr.Key)
			}
			if sr.WarnAt == nil && sr.CriticalAt == nil {
				add("%s series %q sets thresholdOf without warnAt or criticalAt", ctx, sr.Key)
			}
		}
		checkUsageThresholds(ctx, c.Usage, add)
	case TimelineConfig:
		if c.Watch != nil {
			checkStreamSource(ctx+" watch", c.Watch)
		}
	case QueryEditorConfig:
		checkWriteRouteID(ctx+" cancelRouteId", c.CancelRouteID)
		checkRouteID(ctx+" completionRouteId", c.CompletionRouteID)
		checkStreamControls(ctx, c.Controls, checkReadSource, add)
	case CanvasConfig:
		switch c.ScaleMode {
		case "", CanvasScaleResize, CanvasScaleFit, CanvasScaleScroll:
		default:
			add("%s scaleMode %q is not supported", ctx, c.ScaleMode)
		}
		if c.Width < 0 || c.Height < 0 {
			add("%s width and height must be non-negative", ctx)
		}
		if (c.Width == 0) != (c.Height == 0) {
			add("%s width and height must be declared together", ctx)
		}
		if (c.ScaleMode == CanvasScaleFit || c.ScaleMode == CanvasScaleScroll) && (c.Width <= 0 || c.Height <= 0) {
			add("%s scaleMode %s requires positive width and height", ctx, c.ScaleMode)
		}
	case GraphConfig:
		switch c.Layout {
		case "", GraphLayoutGrid, GraphLayoutLR, GraphLayoutTB, GraphLayoutManual:
		default:
			add("%s layout %q is not supported", ctx, c.Layout)
		}
		if c.ExpandRouteID != "" {
			checkReadSource(ctx+" expandRouteId", DataSource{RouteID: c.ExpandRouteID})
		}
	case KVConfig:
		checkWriteRouteID(ctx+" createRouteId", c.CreateRouteID)
		checkRouteID(ctx+" readRouteId", c.ReadRouteID)
		checkWriteRouteID(ctx+" writeRouteId", c.WriteRouteID)
		checkWriteRouteID(ctx+" deleteRouteId", c.DeleteRouteID)
		checkRouteID(ctx+" membersRouteId", c.MembersRouteID)
		checkWriteRouteID(ctx+" memberWriteRouteId", c.MemberWriteRouteID)
		checkWriteRouteID(ctx+" memberDeleteRouteId", c.MemberDeleteRouteID)
		checkWriteRouteID(ctx+" expireRouteId", c.ExpireRouteID)
		checkWriteRouteID(ctx+" renameRouteId", c.RenameRouteID)
		checkWriteRouteID(ctx+" copyRouteId", c.CopyRouteID)
		switch c.OriginalKey {
		case "key", "type", "value", "force":
			add("%s originalKey %q collides with a save body key", ctx, c.OriginalKey)
		}
	case HTTPClientConfig:
		checkWriteRouteID(ctx+" executeRouteId", c.ExecuteRouteID)
	case TaskProgressConfig:
		checkWriteRouteID(ctx+" cancelRouteId", c.CancelRouteID)
		checkWriteRouteID(ctx+" retryRouteId", c.RetryRouteID)
	case WasmConfig:
		assetPaths := map[string]bool{}
		if c.Entry == "" {
			add("%s entry is required", ctx)
		}
		switch c.Runtime {
		case "", WasmRuntimeGo, WasmRuntimeGeneric:
		default:
			add("%s runtime %q is not supported", ctx, c.Runtime)
		}
		switch c.ScaleMode {
		case "", WasmScaleResize, WasmScaleFit, WasmScaleScroll:
		default:
			add("%s scaleMode %q is not supported", ctx, c.ScaleMode)
		}
		if c.Width < 0 || c.Height < 0 {
			add("%s width and height must be non-negative", ctx)
		}
		if (c.Width == 0) != (c.Height == 0) {
			add("%s width and height must be declared together", ctx)
		}
		if c.ScaleMode == WasmScaleFit && (c.Width == 0 || c.Height == 0) {
			add("%s scaleMode fit requires width and height", ctx)
		}
		for i, asset := range c.Assets {
			if asset.Path == "" {
				add("%s assets[%d].path is required", ctx, i)
			} else if assetPaths[asset.Path] {
				add("%s assets[%d].path %q is duplicated", ctx, i, asset.Path)
			}
			assetPaths[asset.Path] = true
			checkReadSource(fmt.Sprintf("%s assets[%d].source", ctx, i), asset.Source)
		}
		if c.Entry != "" && !assetPaths[c.Entry] {
			add("%s entry %q is not declared in assets", ctx, c.Entry)
		}
		for i, script := range c.Boot.Scripts {
			if !assetPaths[script] {
				add("%s boot.scripts[%d] %q is not declared in assets", ctx, i, script)
			}
		}
		for i, route := range c.Bridge.Routes {
			routeCtx := fmt.Sprintf("%s bridge.routes[%d].routeId", ctx, i)
			checkBridgeRoute(routeCtx, route)
		}
		for i, stream := range c.Bridge.Streams {
			checkStreamSource(fmt.Sprintf("%s bridge.streams[%d]", ctx, i), &DataSource{RouteID: stream.RouteID, Method: MethodWS, Params: stream.Params})
		}
	case WebProxyConfig:
		validateWebProxyConfig(ctx, c, add)
	case DashboardConfig:
		for _, cell := range c.Cells {
			recursePanel(fmt.Sprintf("%s cell %q", ctx, cell.Key), cell)
		}
	case SplitConfig:
		for _, child := range c.Panels {
			recursePanel(fmt.Sprintf("%s split panel %q", ctx, child.Key), child.Panel)
		}
	}
}

func validateWebProxyConfig(ctx string, c WebProxyConfig, add func(string, ...any)) {
	if c.Path != "" && !validWebProxyPath(c.Path) {
		add("%s path must be an absolute proxy path without a scheme or host", ctx)
	}
	seen := map[WebProxyCapability]bool{}
	for i, capability := range c.Capabilities {
		switch capability {
		case WebProxyCapabilityClipboard, WebProxyCapabilityDownloads, WebProxyCapabilityFullscreen, WebProxyCapabilityPopups:
		default:
			add("%s capabilities[%d] %q is not supported", ctx, i, capability)
			continue
		}
		if seen[capability] {
			add("%s capabilities[%d] %q is duplicated", ctx, i, capability)
		}
		seen[capability] = true
	}
}

func validWebProxyPath(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.HasPrefix(path, `/\`) {
		return false
	}
	if strings.ContainsFunc(path, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return false
	}
	parsed, err := url.Parse(path)
	if err != nil {
		return false
	}
	return !parsed.IsAbs() && parsed.Host == "" && strings.HasPrefix(parsed.Path, "/")
}

func validateTableConfig(ctx string, c TableConfig, add func(string, ...any)) {
	if c.Editable && c.Insert == nil && c.Update == nil && c.Delete == nil {
		add("%s editable table must declare insert, update, or delete", ctx)
	}
	for _, key := range c.RowKey {
		if strings.TrimSpace(key) == "" {
			add("%s rowKey contains an empty field", ctx)
		}
	}
	for _, col := range c.Columns {
		validateTableColumn(ctx, col, add)
	}
	validateTableControls(ctx, c.Controls, add)
	if c.Tree != nil {
		validateTableTree(ctx, *c.Tree, c.Controls, add)
	}
	if c.SQLCopy != nil {
		if c.SQLCopy.Quote != SQLQuoteDouble && c.SQLCopy.Quote != SQLQuoteBacktick {
			add("%s sqlCopy has invalid quote %q", ctx, c.SQLCopy.Quote)
		}
		if len(c.SQLCopy.Table) == 0 {
			add("%s sqlCopy must name a table", ctx)
		}
	}
}

func validateTableTree(ctx string, t TableTree, controls []TableControl, add func(string, ...any)) {
	if strings.TrimSpace(t.IDKey) == "" {
		add("%s tree must declare idKey", ctx)
	}
	// A child fetch sets the parent param; if a control used it too, every
	// child fetch would flip that control.
	parent := t.Parent()
	if parent == t.WhenParam {
		add("%s tree parentParam %q must differ from whenParam", ctx, parent)
	}
	whenDeclared := t.WhenParam == ""
	for _, ctrl := range controls {
		if ctrl.Param == parent {
			add("%s tree parentParam %q collides with a control's param", ctx, parent)
		}
		if ctrl.Param == t.WhenParam {
			whenDeclared = true
		}
	}
	if !whenDeclared {
		add("%s tree whenParam %q must be one of the table's controls", ctx, t.WhenParam)
	}
}

func validateTableControls(ctx string, controls []TableControl, add func(string, ...any)) {
	seen := map[string]bool{}
	for i, ctrl := range controls {
		where := fmt.Sprintf("%s control[%d]", ctx, i)
		if strings.TrimSpace(ctrl.Param) == "" {
			add("%s has an empty param", where)
		} else if seen[ctrl.Param] {
			add("%s repeats param %q", where, ctrl.Param)
		}
		seen[ctrl.Param] = true
		if strings.TrimSpace(ctrl.Label) == "" {
			add("%s needs a label", where)
		}
		switch ctrl.Type {
		case "", TableControlToggle:
			if ctrl.On == "" {
				add("%s toggle must declare on, the value sent while it is on", where)
			}
			if ctrl.Default != "" && ctrl.Default != ctrl.On {
				add("%s toggle default must be empty or equal on", where)
			}
			if len(ctrl.Options) > 0 {
				add("%s toggle cannot declare options", where)
			}
		case TableControlSelect:
			if len(ctrl.Options) == 0 {
				add("%s select must declare options", where)
			}
			found := ctrl.Default == ""
			for _, o := range ctrl.Options {
				found = found || o.Value == ctrl.Default
			}
			if !found {
				add("%s default %q is not one of its options", where, ctrl.Default)
			}
		default:
			add("%s has invalid type %q", where, ctrl.Type)
		}
	}
}

func validateTableColumn(ctx string, col Column, add func(string, ...any)) {
	if strings.TrimSpace(col.Key) == "" {
		add("%s column has an empty key", ctx)
	}
	if col.Editable && col.ReadOnly {
		add("%s column %q cannot be both editable and readOnly", ctx, col.Key)
	}
	if !col.Editable && col.Editor != "" {
		add("%s column %q declares editor without editable", ctx, col.Key)
	}
	switch col.Editor {
	case "":
		if col.Editable {
			add("%s editable column %q must declare editor", ctx, col.Key)
		}
	case ColumnEditorText, ColumnEditorTextarea, ColumnEditorNumber, ColumnEditorToggle, ColumnEditorSelect, ColumnEditorJSON:
	default:
		add("%s column %q has invalid editor %q", ctx, col.Key, col.Editor)
	}
	if col.Editor == ColumnEditorSelect && len(col.Options) == 0 {
		add("%s column %q select editor requires options", ctx, col.Key)
	}
	if len(col.FilterOps) > 0 && !col.Filterable {
		add("%s column %q declares filterOps without filterable", ctx, col.Key)
	}
	for _, op := range col.FilterOps {
		if !op.Valid() {
			add("%s column %q has invalid filter operator %q", ctx, col.Key, op)
		}
	}
	validateColumnSizing(ctx, col, add)
	checkBoolLabels(ctx, col, add)
}

func checkBoolLabels(ctx string, col Column, add func(string, ...any)) {
	if col.BoolLabels == nil {
		return
	}
	if col.Type != ColumnBool || len(col.BoolLabels) != 2 || strings.TrimSpace(col.BoolLabels[0]) == "" || strings.TrimSpace(col.BoolLabels[1]) == "" {
		add("%s column %q boolLabels needs a bool column and two non-empty labels (true, false)", ctx, col.Key)
	}
}

var cssLength = regexp.MustCompile(`^\d+(\.\d+)?(rem|px)$`)

func validateColumnSizing(ctx string, col Column, add func(string, ...any)) {
	px := map[string]float64{}
	for name, v := range map[string]string{"width": col.Width, "minWidth": col.MinWidth, "maxWidth": col.MaxWidth} {
		if v == "" {
			continue
		}
		if !cssLength.MatchString(v) {
			add("%s column %q %s %q must be a rem or px length", ctx, col.Key, name, v)
			continue
		}
		px[name] = lengthPx(v)
	}
	if lo, ok := px["minWidth"]; ok {
		if hi, ok := px["maxWidth"]; ok && lo > hi {
			add("%s column %q minWidth is wider than maxWidth", ctx, col.Key)
		}
	}
	switch col.Priority {
	case "", ColumnPriorityHigh, ColumnPriorityLow:
	default:
		add("%s column %q has invalid priority %q", ctx, col.Key, col.Priority)
	}
	switch col.Truncate {
	case "", TruncateEnd, TruncateMiddle:
	default:
		add("%s column %q has invalid truncate %q", ctx, col.Key, col.Truncate)
	}
}

func lengthPx(v string) float64 {
	if n, ok := strings.CutSuffix(v, "px"); ok {
		f, _ := strconv.ParseFloat(n, 64)
		return f
	}
	f, _ := strconv.ParseFloat(strings.TrimSuffix(v, "rem"), 64)
	return f * 16
}

func checkUsageThresholds(ctx string, fields []ObjectDetailField, add func(string, ...any)) {
	for _, f := range fields {
		if f.Usage != nil {
			checkThresholds(ctx+" usage "+f.Key, f.Usage.WarnAt, f.Usage.CriticalAt, f.Usage.LowerIsWorse, add)
		}
	}
}

// checkThresholds rejects a critical threshold the value reaches before the
// warning one, which would never show the warning.
func checkThresholds(ctx string, warn, critical *float64, lowerIsWorse bool, add func(string, ...any)) {
	if warn == nil || critical == nil {
		return
	}
	w, c := *warn, *critical
	if lowerIsWorse && c > w {
		add("%s criticalAt %g is above warnAt %g; with lowerIsWorse the critical threshold is the lower one", ctx, c, w)
	}
	if !lowerIsWorse && c < w {
		add("%s criticalAt %g is below warnAt %g; set lowerIsWorse when a low value is the bad one", ctx, c, w)
	}
}

// checkStreamControls requires each control to name its param and to offer
// either fixed options or an options route, not both.
func checkStreamControls(ctx string, controls []StreamControl, checkReadSource func(string, DataSource), add func(string, ...any)) {
	for i, ctrl := range controls {
		at := fmt.Sprintf("%s control[%d]", ctx, i)
		if ctrl.Param == "" {
			add("%s is missing a param", at)
		}
		switch {
		case ctrl.OptionsSource != nil && len(ctrl.Options) > 0:
			add("%s has both options and an optionsSource", at)
		case ctrl.OptionsSource != nil:
			checkReadSource(at+" optionsSource", *ctrl.OptionsSource)
		case len(ctrl.Options) == 0:
			add("%s has neither options nor an optionsSource", at)
		}
	}
}
