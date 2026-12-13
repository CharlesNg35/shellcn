package service

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// TrustServerIdentity pins a server identity the user accepted from a trust
// challenge, storing value in a config field the plugin declared as a pin,
// after the field's own validators accept it.
func (s *ConnectionService) TrustServerIdentity(ctx context.Context, conn models.Connection, field, value string) (models.Connection, error) {
	m, ok := s.plugins.Manifest(conn.Protocol)
	if !ok {
		return models.Connection{}, fmt.Errorf("%w: unknown protocol %q", plugin.ErrInvalidInput, conn.Protocol)
	}
	f, ok := pinField(m.Config, field)
	if !ok {
		return models.Connection{}, fmt.Errorf("%w: %s cannot store a trusted identity", plugin.ErrInvalidInput, field)
	}
	only := plugin.Schema{Groups: []plugin.Group{{Fields: []plugin.Field{f}}}}
	if err := only.ValidateValues(map[string]any{field: value}, nil); err != nil {
		return models.Connection{}, err
	}
	config := maps.Clone(conn.Config)
	if config == nil {
		config = map[string]any{}
	}
	config[field] = value
	conn.Config = config
	conn.UpdatedAt = time.Now()
	if err := s.conns.Update(ctx, &conn); err != nil {
		return models.Connection{}, conflictMessage(err)
	}
	return conn, nil
}

func pinField(schema plugin.Schema, key string) (plugin.Field, bool) {
	for _, group := range schema.Groups {
		for _, f := range group.Fields {
			if f.Key == key {
				return f, f.Pin && !f.Secret && (f.Type == plugin.FieldText || f.Type == plugin.FieldTextarea)
			}
		}
	}
	return plugin.Field{}, false
}
