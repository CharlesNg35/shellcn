package service

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Duplicate stores a copy of src owned by ownerID. Inline secrets are copied as
// ciphertext; credential references the new owner cannot use are dropped so the
// copy never borrows access it was not granted.
func (s *ConnectionService) Duplicate(ctx context.Context, ownerID string, src models.Connection) (models.Connection, error) {
	m, ok := s.plugins.Manifest(src.Protocol)
	if !ok {
		return models.Connection{}, fmt.Errorf("%w: unknown protocol %q", plugin.ErrInvalidInput, src.Protocol)
	}
	owned, err := s.conns.ListByOwner(ctx, ownerID)
	if err != nil {
		return models.Connection{}, err
	}
	config := maps.Clone(src.Config)
	if config == nil {
		config = map[string]any{}
	}
	s.dropUnusableCredentialRefs(ctx, ownerID, src.Protocol, m.Config, config)
	withoutAdminOnly(m.Config, config)

	now := time.Now()
	conn := models.Connection{
		ID:                 uuid.NewString(),
		Name:               copyName(src.Name, owned),
		Protocol:           src.Protocol,
		OwnerID:            ownerID,
		Transport:          src.Transport,
		Config:             config,
		Secrets:            maps.Clone(src.Secrets),
		Recording:          maps.Clone(src.Recording),
		RetentionDays:      src.RetentionDays,
		AIMode:             src.AIMode,
		AIAllowDestructive: src.AIAllowDestructive,
		AIAutoApprove:      src.AIAutoApprove,
		Environment:        src.Environment,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.conns.Create(ctx, &conn); err != nil {
		return models.Connection{}, err
	}
	return conn, nil
}

func (s *ConnectionService) dropUnusableCredentialRefs(ctx context.Context, ownerID, protocol string, schema plugin.Schema, config map[string]any) {
	for _, key := range credentialRefKeys(schema) {
		id, _ := config[key].(string)
		if strings.TrimSpace(id) == "" {
			continue
		}
		field := schemaField(schema, key)
		if s.creds == nil || s.creds.EnsureUsableFor(ctx, ownerID, id, credentialSelectorKinds(field.Credential), protocol) != nil {
			delete(config, key)
		}
	}
}

func schemaField(schema plugin.Schema, key string) plugin.Field {
	for _, g := range schema.Groups {
		for _, f := range g.Fields {
			if f.Key == key {
				return f
			}
		}
	}
	return plugin.Field{}
}

func copyName(name string, owned []models.Connection) string {
	taken := make(map[string]bool, len(owned))
	for _, c := range owned {
		taken[c.Name] = true
	}
	candidate := name + " (copy)"
	for n := 2; taken[candidate]; n++ {
		candidate = fmt.Sprintf("%s (copy %d)", name, n)
	}
	return candidate
}
