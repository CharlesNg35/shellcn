package service

import (
	"context"
	"slices"
	"time"

	"github.com/charlesng35/shellcn/internal/models"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Admin-only settings are vetted for the target an administrator saw, such as
// host folders pinned on one Docker host. They do not follow the connection
// to another target: changing its transport or a plain setting, enrolling an
// agent, or duplicating it clears them until an administrator sets them again.

// targetChanged reports whether next reaches a different target than
// existing: another transport, or a change to a setting that is neither
// secret, a credential reference, nor admin-only.
func targetChanged(schema plugin.Schema, existing models.Connection, transport string, next map[string]any) bool {
	if transportOrDirect(transport) != transportOrDirect(existing.Transport) {
		return true
	}
	stored := schema.VisibleValues(schema.ValuesWithDefaults(existing.Config), connectionSchemaContext(existing.Protocol, existing.Transport))
	for _, g := range schema.Groups {
		for _, f := range g.Fields {
			if f.AdminOnly || f.Secret || f.Type == plugin.FieldPassword || f.Type == plugin.FieldCredentialRef {
				continue
			}
			if settingText(stored[f.Key]) != settingText(next[f.Key]) {
				return true
			}
		}
	}
	return false
}

// clearStaleAdminOnly blanks, in next, every admin-only setting the request
// left as stored, and returns their keys. A request that changes any of them
// is an administrator setting them for the new target, and keeps them all.
func clearStaleAdminOnly(schema plugin.Schema, before, next map[string]any) []string {
	if len(AdminOnlyChanges(schema, before, next)) > 0 {
		return nil
	}
	var cleared []string
	for key := range adminOnlyKeys(schema) {
		was := settingText(before[key])
		if was == "" || settingText(next[key]) != was {
			continue
		}
		delete(next, key)
		cleared = append(cleared, key)
	}
	slices.Sort(cleared)
	return cleared
}

// withoutAdminOnly drops every admin-only setting from config.
func withoutAdminOnly(schema plugin.Schema, config map[string]any) {
	for key := range adminOnlyKeys(schema) {
		delete(config, key)
	}
}

// ClearAdminOnly blanks a connection's admin-only settings, as when a new
// agent is enrolled for it. It reports the cleared keys; with none set it
// stores nothing.
func (s *ConnectionService) ClearAdminOnly(ctx context.Context, conn models.Connection) (models.Connection, []string, error) {
	m, ok := s.plugins.Manifest(conn.Protocol)
	if !ok {
		return conn, nil, nil
	}
	next := map[string]any{}
	for k, v := range conn.Config {
		next[k] = v
	}
	cleared := clearStaleAdminOnly(m.Config, conn.Config, next)
	if len(cleared) == 0 {
		return conn, nil, nil
	}
	updated := conn
	updated.Config = next
	updated.UpdatedAt = time.Now()
	if err := s.conns.Update(ctx, &updated); err != nil {
		return conn, nil, conflictMessage(err)
	}
	return updated, cleared, nil
}

// ClearedAdminSettings lists the admin-only settings an update cleared for a
// new target: set before, sent unchanged, and blank after.
func (s *ConnectionService) ClearedAdminSettings(protocol string, before, sent, after map[string]any) []string {
	m, _ := s.plugins.Manifest(protocol)
	var out []string
	for key := range adminOnlyKeys(m.Config) {
		was := settingText(before[key])
		if was != "" && settingText(sent[key]) == was && settingText(after[key]) == "" {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return out
}

// AdminSettingLabels names admin-only settings by their labels.
func (s *ConnectionService) AdminSettingLabels(protocol string, keys []string) []string {
	m, _ := s.plugins.Manifest(protocol)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, fieldLabel(m.Config, k))
	}
	return out
}

func transportOrDirect(t string) string {
	if t == "" {
		return string(plugin.TransportDirect)
	}
	return t
}
