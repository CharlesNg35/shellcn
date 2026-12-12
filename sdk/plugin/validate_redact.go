package plugin

import (
	"fmt"
	"regexp"
	"strings"
)

var redactSegment = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// validateRedaction checks a route's redaction contract: redaction is only
// enforced on request/response routes, paths name object keys, and a route
// that reveals a secret is an explicit, privileged read.
func validateRedaction(rt Route, add func(string, ...any)) {
	if len(rt.Redact) > 0 && rt.Method == MethodWS {
		add("route %q redacts a stream; stream frames are not redacted, so serve the value through a request route", rt.ID)
	}
	for _, path := range rt.Redact {
		for _, segment := range strings.Split(path, ".") {
			if !redactSegment.MatchString(segment) {
				add("route %q redact path %q must be dot-separated object keys (lists are traversed automatically)", rt.ID, path)
				break
			}
		}
	}
	if rt.RevealsSecret {
		if rt.Method != MethodGet {
			add("route %q reveals a secret and must be a GET route", rt.ID)
		}
		if rt.Risk != RiskPrivileged {
			add("route %q reveals a secret and must be privileged", rt.ID)
		}
	}
}

// checkRedactedSource rejects a redacting route as the source of a panel that
// can edit and save its data, which would write the mask over the secret.
func checkRedactedSource(ctx string, typ PanelType, config PanelConfig, source *DataSource, routes map[string]Route, add func(string, ...any)) {
	if source == nil || len(routes[source.RouteID].Redact) == 0 || readOnlyPanel(typ, config) {
		return
	}
	add("%s source %q redacts values and cannot feed an editable %s panel", ctx, source.RouteID, typ)
}

func readOnlyPanel(typ PanelType, config PanelConfig) bool {
	switch typ {
	case PanelObjectDetail:
		return true
	case PanelTable:
		c, _ := config.(TableConfig)
		return !c.Editable && !c.StagedEdits && c.Insert == nil && c.Update == nil
	}
	return false
}

// checkActionRedaction applies the same rule to panels opened by actions: a
// dock or dialog panel fed by its own redacting route, and panels opened by an
// onSuccess effect.
func checkActionRedaction(actions []Action, routes map[string]Route, add func(string, ...any)) {
	for _, action := range actions {
		if action.Panel != "" && (action.Open == OpenDock || action.Open == OpenDialog) {
			checkRedactedSource(fmt.Sprintf("action %q panel", action.ID), action.Panel, action.Config, &DataSource{RouteID: action.RouteID}, routes, add)
		}
		if action.OnSuccess == nil {
			continue
		}
		for i, effect := range action.OnSuccess.effects() {
			if effect.Type != ActionEffectOpenPanel || effect.OpenPanel == nil {
				continue
			}
			op := effect.OpenPanel
			checkRedactedSource(fmt.Sprintf("action %q onSuccess.effects[%d].openPanel", action.ID, i), op.Panel, op.Config, op.Source, routes, add)
		}
	}
}
