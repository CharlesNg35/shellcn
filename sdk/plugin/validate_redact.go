package plugin

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	redactSegment = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	redactPattern = regexp.MustCompile(`^[A-Za-z0-9_*?-]+$`)
)

func validRedactPath(p string, globLast bool) bool {
	segments := strings.Split(p, ".")
	for i, segment := range segments {
		if globLast && i == len(segments)-1 {
			if !redactPattern.MatchString(segment) {
				return false
			}
			continue
		}
		if !redactSegment.MatchString(segment) {
			return false
		}
	}
	return true
}

// validateRedaction checks a route's redaction contract: redaction is only
// enforced on request/response routes, paths name object keys, and a route
// that reveals a secret is an explicit, privileged read.
func validateRedaction(rt Route, add func(string, ...any)) {
	if !rt.Redaction().Empty() && rt.Method == MethodWS {
		add("route %q redacts a stream; stream frames are not redacted, so serve the value through a request route", rt.ID)
	}
	for _, p := range rt.Redact {
		if !validRedactPath(p, true) {
			add("route %q redact path %q must be dot-separated object keys, the last one optionally a glob such as *password* (lists are traversed automatically)", rt.ID, p)
		}
	}
	for _, p := range rt.RedactCredentials {
		if !validRedactPath(p, true) {
			add("route %q redactCredentials path %q must be dot-separated object keys, the last one optionally a glob", rt.ID, p)
		}
	}
	validateShowOnce(rt, add)
	for i, rule := range rt.RedactWhen {
		if rule.Path != "" && !validRedactPath(rule.Path, false) {
			add("route %q redactWhen[%d] path %q must be dot-separated object keys", rt.ID, i, rule.Path)
		}
		if !redactSegment.MatchString(rule.Field) {
			add("route %q redactWhen[%d] must name the field to mask", rt.ID, i)
		}
		if len(conditionFields(&rule.When)) == 0 {
			add("route %q redactWhen[%d] needs a condition over the row's fields", rt.ID, i)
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

// validateShowOnce keeps a show-once secret to the response of the write that
// creates it, so it is never re-read, cached or listed.
func validateShowOnce(rt Route, add func(string, ...any)) {
	if len(rt.ShowOnce) == 0 {
		return
	}
	for _, p := range rt.ShowOnce {
		if !validRedactPath(p, false) {
			add("route %q showOnce path %q must be dot-separated object keys", rt.ID, p)
		}
	}
	if rt.Method == MethodGet || rt.Method == MethodWS {
		add("route %q shows a secret once and must be the write that creates it, not a %s route", rt.ID, rt.Method)
	}
	if rt.RevealsSecret {
		add("route %q cannot both reveal a secret and show one once", rt.ID)
	}
}

// checkRedactedSource rejects a redacting route as the source of a panel that
// can edit and save its data, which would write the mask over the secret.
func checkRedactedSource(ctx string, typ PanelType, config PanelConfig, source *DataSource, routes map[string]Route, add func(string, ...any)) {
	if source == nil || routes[source.RouteID].Redaction().Empty() || readOnlyPanel(typ, config) {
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
		if action.Bulk && len(routes[action.RouteID].ShowOnce) > 0 {
			add("action %q runs on several rows but its route shows a secret once; a bulk run cannot show each one", action.ID)
		}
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
