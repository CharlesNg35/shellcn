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
// challenge, storing value in the plugin's declared non-secret config field.
func (s *ConnectionService) TrustServerIdentity(ctx context.Context, conn models.Connection, field, value string) (models.Connection, error) {
	m, ok := s.plugins.Manifest(conn.Protocol)
	if !ok {
		return models.Connection{}, fmt.Errorf("%w: unknown protocol %q", plugin.ErrInvalidInput, conn.Protocol)
	}
	if !hasPlainTextField(m.Config, field) {
		return models.Connection{}, fmt.Errorf("%w: %s cannot store a trusted identity", plugin.ErrInvalidInput, field)
	}
	config := maps.Clone(conn.Config)
	if config == nil {
		config = map[string]any{}
	}
	config[field] = value
	conn.Config = config
	conn.UpdatedAt = time.Now()
	if err := s.conns.Update(ctx, &conn); err != nil {
		return models.Connection{}, err
	}
	return conn, nil
}

func hasPlainTextField(schema plugin.Schema, key string) bool {
	for _, group := range schema.Groups {
		for _, f := range group.Fields {
			if f.Key == key {
				return !f.Secret && (f.Type == plugin.FieldText || f.Type == plugin.FieldTextarea)
			}
		}
	}
	return false
}
