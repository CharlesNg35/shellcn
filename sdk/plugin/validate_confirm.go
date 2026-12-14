package plugin

import (
	"fmt"
	"regexp"
	"strings"
)

var templateToken = regexp.MustCompile(`\$\{([^}]*)\}`)

// identityKeys are the ResourceIdentity keys ${resource.*} and ${panel.*} name.
var identityKeys = map[string]bool{"kind": true, "scope": true, "namespace": true, "name": true, "uid": true}

// connectionKeys are the connection facts ${connection.*} names.
var connectionKeys = map[string]bool{"id": true, "name": true, "protocol": true}

// validateConfirmTemplates checks the tokens of an action's Target,
// ConfirmPhrase, ConfirmText and SuccessText. They resolve in the confirm dialog, from:
// ${record.*} the row, ${resource.*} the object the action targets (the row's
// ref on a row action, the shown resource otherwise), ${panel.*} the resource
// the hosting panel shows, ${input.*} the values typed into the action's
// input form, ${option.*} the label of the option an input value matches (the
// value itself when none does), and ${connection.*} the connection.
func validateConfirmTemplates(a Action, routes map[string]Route, add func(string, ...any)) {
	var input *Schema
	if rt, ok := routes[a.RouteID]; ok {
		input = rt.Input
	}
	checks := []struct{ name, tmpl string }{
		{"target", a.Target},
		{"confirmPhrase", a.ConfirmPhrase},
		{"confirmText", a.ConfirmText},
		{"successText", a.SuccessText},
	}
	for i, n := range a.ConfirmNotes {
		checks = append(checks, struct{ name, tmpl string }{fmt.Sprintf("confirmNotes[%d]", i), n.Text})
	}
	for _, t := range checks {
		for _, m := range templateToken.FindAllStringSubmatch(t.tmpl, -1) {
			if msg := confirmTokenProblem(strings.TrimSpace(m[1]), input); msg != "" {
				add("action %q %s %q: %s", a.ID, t.name, t.tmpl, msg)
			}
		}
	}
}

// validateConfirmNotes checks that each note has text and a condition over
// fields of the route's Input.
func validateConfirmNotes(a Action, routes map[string]Route, add func(string, ...any)) {
	if len(a.ConfirmNotes) == 0 {
		return
	}
	rt, ok := routes[a.RouteID]
	if !ok || rt.Input == nil {
		add("action %q has confirmNotes but its route has no Input schema to evaluate them over", a.ID)
		return
	}
	for i, n := range a.ConfirmNotes {
		if strings.TrimSpace(n.Text) == "" || n.When == nil {
			add("action %q confirmNotes[%d] needs text and a when condition", a.ID, i)
			continue
		}
		for _, field := range conditionFields(n.When) {
			key, _, _ := strings.Cut(field, ".")
			if !rt.Input.hasField(key) {
				add("action %q confirmNotes[%d] references %q, which is not a field of its route's Input", a.ID, i, field)
			}
		}
	}
}

func confirmTokenProblem(expr string, input *Schema) string {
	root, rest, _ := strings.Cut(expr, ".")
	switch root {
	case "record":
		if rest == "" {
			return "${record.*} needs a field name"
		}
	case "resource", "panel":
		if !identityKeys[rest] {
			return "${" + root + ".*} names a resource identity key: kind, scope, namespace, name or uid"
		}
	case "connection":
		if !connectionKeys[rest] {
			return "${connection.*} names id, name or protocol"
		}
	case "input":
		key, _, _ := strings.Cut(rest, ".")
		_, msg := inputField(root, key, input)
		return msg
	case "option":
		f, msg := inputField(root, rest, input)
		if msg == "" && len(f.Options) == 0 && f.OptionsSource == nil {
			return "${option." + rest + "} names a field with Options or an OptionsSource"
		}
		return msg
	default:
		return "tokens are ${record.*}, ${resource.*}, ${panel.*}, ${input.*}, ${option.*} or ${connection.*}"
	}
	return ""
}

func inputField(root, key string, input *Schema) (Field, string) {
	token := "${" + root + "." + key + "}"
	if input == nil {
		return Field{}, "${" + root + ".*} needs a route with an Input schema"
	}
	f, ok := input.field(key)
	if !ok {
		return Field{}, token + " is not a field of the route's Input"
	}
	if f.Secret || f.Type == FieldPassword || f.Type == FieldCredentialRef {
		return Field{}, token + " is a secret; the dialog title and result toast would show it"
	}
	return f, ""
}

// criticalRisks are the tiers a typed confirmation may guard. It is an
// explicit set, not a rank comparison: risk order is not permission order (a
// manage grant runs destructive routes but not privileged ones).
var criticalRisks = map[RiskLevel]bool{RiskDestructive: true, RiskPrivileged: true}

// validateCriticalWhen checks a conditional criticality: only on a
// destructive or privileged route, never together with Critical, and only
// over fields the route's Input declares (the values the request carries).
func validateCriticalWhen(rt Route, add func(string, ...any)) {
	if rt.CriticalWhen == nil {
		return
	}
	if !criticalRisks[rt.Risk] {
		add("route %q has criticalWhen but its risk is %q; only destructive or privileged routes can be critical", rt.ID, rt.Risk)
	}
	if rt.Critical {
		add("route %q sets both critical and criticalWhen; critical already applies to every request", rt.ID)
	}
	if rt.Input == nil {
		add("route %q has criticalWhen but no Input schema to evaluate it over", rt.ID)
		return
	}
	for _, field := range conditionFields(rt.CriticalWhen) {
		key, _, _ := strings.Cut(field, ".")
		if !rt.Input.hasField(key) {
			add("route %q criticalWhen references %q, which is not a field of its Input", rt.ID, field)
		}
	}
}

func conditionFields(c *Condition) []string {
	if c == nil {
		return nil
	}
	var out []string
	for _, r := range append(append([]Rule(nil), c.AllOf...), c.AnyOf...) {
		out = append(out, r.Field)
	}
	for i := range c.All {
		out = append(out, conditionFields(&c.All[i])...)
	}
	for i := range c.Any {
		out = append(out, conditionFields(&c.Any[i])...)
	}
	return append(out, conditionFields(c.Not)...)
}

func (s Schema) hasField(key string) bool {
	_, ok := s.field(key)
	return ok
}

func (s Schema) field(key string) (Field, bool) {
	for _, g := range s.Groups {
		for _, f := range g.Fields {
			if f.Key == key {
				return f, true
			}
		}
	}
	return Field{}, false
}
