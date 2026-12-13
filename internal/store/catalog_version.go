package store

import (
	"context"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/charlesng35/shellcn/internal/models"
)

type gormCatalogVersionStore struct{ db *gorm.DB }

func (s *gormCatalogVersionStore) Get(ctx context.Context, userID string) (CatalogVersions, error) {
	var rows []models.CatalogVersion
	if err := s.db.WithContext(ctx).Where("scope IN ?", []string{models.CatalogScopeGlobal, userID}).Find(&rows).Error; err != nil {
		return CatalogVersions{}, err
	}
	return versionsOf(rows, userID), nil
}

func (s *gormCatalogVersionStore) Bump(ctx context.Context, scope string) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "scope"}},
		DoUpdates: clause.Assignments(map[string]any{"version": gorm.Expr("catalog_versions.version + 1")}),
	}).Create(&models.CatalogVersion{Scope: scope, Version: 1}).Error
}

type memCatalogVersionStore struct {
	mu sync.Mutex
	m  map[string]int64
}

func (s *memCatalogVersionStore) Get(_ context.Context, userID string) (CatalogVersions, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return CatalogVersions{Global: s.m[models.CatalogScopeGlobal], User: s.m[userID]}, nil
}

func (s *memCatalogVersionStore) Bump(_ context.Context, scope string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[scope]++
	return nil
}

func versionsOf(rows []models.CatalogVersion, userID string) CatalogVersions {
	var v CatalogVersions
	for _, r := range rows {
		switch r.Scope {
		case models.CatalogScopeGlobal:
			v.Global = r.Version
		case userID:
			v.User = r.Version
		}
	}
	return v
}

// withCatalogVersions bumps the catalog version after every write that can
// change what a connection list shows: connections, grants, users (owner names),
// policies and protocol settings for everyone; folders and placements for their
// user. The bump follows a successful write, so a client that revalidates in
// between refetches once more rather than keeping a stale list. A failed bump is
// not reported: the write itself succeeded and retrying it would duplicate it.
func withCatalogVersions(s *Store) *Store {
	v := s.CatalogVersions
	s.Users = versionedUsers{s.Users, v}
	s.Connections = versionedConnections{s.Connections, v}
	s.ConnectionFolders = versionedFolders{s.ConnectionFolders, v}
	s.ConnectionPlacements = versionedPlacements{s.ConnectionPlacements, v}
	s.Grants = versionedGrants{s.Grants, v}
	s.Policies = versionedPolicies{s.Policies, v}
	s.ProtocolSettings = versionedProtocolSettings{s.ProtocolSettings, v}
	return s
}

func bumpAfter(ctx context.Context, v CatalogVersionStore, scope string, err error) error {
	if err == nil {
		_ = v.Bump(ctx, scope)
	}
	return err
}

type versionedUsers struct {
	UserStore
	v CatalogVersionStore
}

func (s versionedUsers) Update(ctx context.Context, u *models.User) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.UserStore.Update(ctx, u))
}

func (s versionedUsers) Delete(ctx context.Context, id string) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.UserStore.Delete(ctx, id))
}

type versionedConnections struct {
	ConnectionStore
	v CatalogVersionStore
}

func (s versionedConnections) Create(ctx context.Context, c *models.Connection) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.ConnectionStore.Create(ctx, c))
}

func (s versionedConnections) Update(ctx context.Context, c *models.Connection) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.ConnectionStore.Update(ctx, c))
}

func (s versionedConnections) Delete(ctx context.Context, id string) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.ConnectionStore.Delete(ctx, id))
}

type versionedFolders struct {
	ConnectionFolderStore
	v CatalogVersionStore
}

func (s versionedFolders) Create(ctx context.Context, f *models.ConnectionFolder) error {
	return bumpAfter(ctx, s.v, f.UserID, s.ConnectionFolderStore.Create(ctx, f))
}

func (s versionedFolders) Update(ctx context.Context, f *models.ConnectionFolder) error {
	return bumpAfter(ctx, s.v, f.UserID, s.ConnectionFolderStore.Update(ctx, f))
}

func (s versionedFolders) Delete(ctx context.Context, id string) error {
	scope := models.CatalogScopeGlobal
	if f, err := s.Get(ctx, id); err == nil {
		scope = f.UserID
	}
	return bumpAfter(ctx, s.v, scope, s.ConnectionFolderStore.Delete(ctx, id))
}

type versionedPlacements struct {
	ConnectionPlacementStore
	v CatalogVersionStore
}

func (s versionedPlacements) Set(ctx context.Context, p *models.ConnectionPlacement) error {
	return bumpAfter(ctx, s.v, p.UserID, s.ConnectionPlacementStore.Set(ctx, p))
}

func (s versionedPlacements) SetFavorite(ctx context.Context, userID, connectionID string, favorite bool) error {
	return bumpAfter(ctx, s.v, userID, s.ConnectionPlacementStore.SetFavorite(ctx, userID, connectionID, favorite))
}

func (s versionedPlacements) SetHealth(ctx context.Context, userID, connectionID string, h HealthRecord) (bool, error) {
	written, err := s.ConnectionPlacementStore.SetHealth(ctx, userID, connectionID, h)
	if written {
		_ = s.v.Bump(ctx, userID)
	}
	return written, err
}

func (s versionedPlacements) ClearHealth(ctx context.Context, connectionID string, at time.Time) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.ConnectionPlacementStore.ClearHealth(ctx, connectionID, at))
}

func (s versionedPlacements) Delete(ctx context.Context, userID, connectionID string) error {
	return bumpAfter(ctx, s.v, userID, s.ConnectionPlacementStore.Delete(ctx, userID, connectionID))
}

func (s versionedPlacements) DeleteByConnection(ctx context.Context, connectionID string) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.ConnectionPlacementStore.DeleteByConnection(ctx, connectionID))
}

func (s versionedPlacements) ClearFolder(ctx context.Context, userID, folderID string) error {
	return bumpAfter(ctx, s.v, userID, s.ConnectionPlacementStore.ClearFolder(ctx, userID, folderID))
}

func (s versionedPlacements) MoveFolder(ctx context.Context, userID, folderID, targetFolderID string) error {
	return bumpAfter(ctx, s.v, userID, s.ConnectionPlacementStore.MoveFolder(ctx, userID, folderID, targetFolderID))
}

type versionedGrants struct {
	GrantStore
	v CatalogVersionStore
}

func (s versionedGrants) Create(ctx context.Context, g *models.Grant) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.GrantStore.Create(ctx, g))
}

func (s versionedGrants) Delete(ctx context.Context, id string) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.GrantStore.Delete(ctx, id))
}

func (s versionedGrants) DeleteByConnection(ctx context.Context, connectionID string) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.GrantStore.DeleteByConnection(ctx, connectionID))
}

type versionedPolicies struct {
	PolicyStore
	v CatalogVersionStore
}

func (s versionedPolicies) Create(ctx context.Context, p *models.PolicyRule) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.PolicyStore.Create(ctx, p))
}

func (s versionedPolicies) Delete(ctx context.Context, id string) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.PolicyStore.Delete(ctx, id))
}

type versionedProtocolSettings struct {
	ProtocolSettingStore
	v CatalogVersionStore
}

func (s versionedProtocolSettings) Set(ctx context.Context, p *models.ProtocolSetting) error {
	return bumpAfter(ctx, s.v, models.CatalogScopeGlobal, s.ProtocolSettingStore.Set(ctx, p))
}
