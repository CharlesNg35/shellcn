package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/charlesng35/shellcn/internal/models"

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

// IsAdminOnlyField reports whether a protocol's config field is admin-only.
func (s *ConnectionService) IsAdminOnlyField(protocol, key string) bool {
	m, ok := s.plugins.Manifest(protocol)
	if !ok {
		return false
	}
	_, ok = adminOnlyKeys(m.Config)[key]
	return ok
}

// HasAdminOnly reports whether a protocol declares any admin-only setting.
func (s *ConnectionService) HasAdminOnly(protocol string) bool {
	m, ok := s.plugins.Manifest(protocol)
	return ok && len(adminOnlyKeys(m.Config)) > 0
}

func adminOnlyKeys(schema plugin.Schema) map[string]plugin.Field {
	out := map[string]plugin.Field{}
	for _, g := range schema.Groups {
		for _, f := range g.Fields {
			if f.AdminOnly {
				out[f.Key] = f
			}
		}
	}
	return out
}

// AdminSettingsDetail is the edit view an administrator gets of another
// user's connection: its identity and admin-only settings, nothing else.
func (s *ConnectionService) AdminSettingsDetail(conn models.Connection) ConnectionDetail {
	m, _ := s.plugins.Manifest(conn.Protocol)
	config := map[string]any{}
	for key := range adminOnlyKeys(m.Config) {
		if v, ok := conn.Config[key]; ok {
			config[key] = v
		}
	}
	return ConnectionDetail{
		ID: conn.ID, Name: conn.Name, Protocol: conn.Protocol, Transport: conn.Transport,
		OwnerID: conn.OwnerID, Config: config, Secrets: map[string]string{},
		Recording: map[string]string{}, AdminSettingsOnly: true, Version: conn.Version,
	}
}

// UpdateAdminSettings changes only admin-only settings of a connection, for
// an administrator who does not own it. A value for any other setting must
// equal the stored one; a change to it is refused.
// It reports whether anything changed; an unchanged request stores nothing.
func (s *ConnectionService) UpdateAdminSettings(ctx context.Context, existing models.Connection, values map[string]any, version *int64) (models.Connection, bool, error) {
	if err := checkVersion(existing, version); err != nil {
		return models.Connection{}, false, err
	}
	m, ok := s.plugins.Manifest(existing.Protocol)
	if !ok {
		return models.Connection{}, false, fmt.Errorf("%w: unknown protocol %q", plugin.ErrInvalidInput, existing.Protocol)
	}
	adminKeys := adminOnlyKeys(m.Config)
	changed := map[string]any{}
	for key, v := range values {
		if _, ok := adminKeys[key]; ok {
			changed[key] = v
			continue
		}
		same := reflect.DeepEqual(v, existing.Config[key]) || (isBlank(v) && isBlank(existing.Config[key]))
		if !same {
			return models.Connection{}, false, errOnlyAdminSettings
		}
	}
	var fields []plugin.Field
	for key := range changed {
		fields = append(fields, adminKeys[key])
	}
	if err := (plugin.Schema{Groups: []plugin.Group{{Fields: fields}}}).ValidateValues(changed, nil); err != nil {
		return models.Connection{}, false, err
	}
	if len(AdminOnlyChanges(m.Config, existing.Config, mergedWith(existing.Config, changed))) == 0 {
		return existing, false, nil
	}
	config := map[string]any{}
	maps.Copy(config, existing.Config)
	maps.Copy(config, changed)
	if err := s.checkPluginConfig(ctx, m.Name, config); err != nil {
		return models.Connection{}, false, err
	}
	existing.Config = config
	existing.UpdatedAt = time.Now()
	if err := s.conns.Update(ctx, &existing); err != nil {
		return models.Connection{}, false, conflictMessage(err)
	}
	return existing, true, nil
}

var errOnlyAdminSettings = plugin.Explain(plugin.ErrForbidden, "An administrator can change only the admin settings of another user's connection; its owner changes the rest.")

// ErrOnlyAdminSettings is the refusal of a non-admin-only change by an
// administrator who does not own the connection.
func ErrOnlyAdminSettings() error { return errOnlyAdminSettings }

func mergedWith(base, changes map[string]any) map[string]any {
	out := map[string]any{}
	maps.Copy(out, base)
	maps.Copy(out, changes)
	return out
}

var errConnectionChanged = plugin.Explain(plugin.ErrConflict, "This connection was changed by someone else. Reload to see the latest.")

// CheckVersion refuses a save made from another version of the connection
// than the stored one.
func CheckVersion(existing models.Connection, version *int64) error {
	return checkVersion(existing, version)
}

func checkVersion(existing models.Connection, version *int64) error {
	if version != nil && *version != existing.Version {
		return errConnectionChanged
	}
	return nil
}

func conflictMessage(err error) error {
	if errors.Is(err, models.ErrConflict) {
		return errConnectionChanged
	}
	return err
}
