package service

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// AdminOnlyChanges lists the admin-only settings that differ between two
// connection configs, as "key: old -> new", sorted by key.
func AdminOnlyChanges(schema plugin.Schema, before, after map[string]any) []string {
	var out []string
	for _, g := range schema.Groups {
		for _, f := range g.Fields {
			if !f.AdminOnly {
				continue
			}
			was, now := settingText(before[f.Key]), settingText(after[f.Key])
			if was != now {
				out = append(out, fmt.Sprintf("%s: %q -> %q", f.Key, was, now))
			}
		}
	}
	slices.Sort(out)
	return out
}

func settingText(v any) string {
	if v == nil || (reflect.ValueOf(v).Kind() == reflect.String && strings.TrimSpace(v.(string)) == "") {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func checkAdminOnly(schema plugin.Schema, before, after map[string]any, actorIsAdmin bool) error {
	if actorIsAdmin {
		return nil
	}
	if changes := AdminOnlyChanges(schema, before, after); len(changes) > 0 {
		key, _, _ := strings.Cut(changes[0], ":")
		return plugin.Explain(plugin.ErrForbidden, "Only an administrator can set or change %s on a connection.", fieldLabel(schema, key))
	}
	return nil
}

func fieldLabel(schema plugin.Schema, key string) string {
	for _, g := range schema.Groups {
		for _, f := range g.Fields {
			if f.Key == key && f.Label != "" {
				return f.Label
			}
		}
	}
	return key
}
