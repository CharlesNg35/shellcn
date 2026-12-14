package store_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
)

// storeFactory builds a fresh Store for one test run.
type storeFactory struct {
	name string
	open func(t *testing.T) *store.Store
}

// factories returns every configured backend for the store suite.
func factories() []storeFactory {
	fs := []storeFactory{
		{name: "memory", open: func(_ *testing.T) *store.Store { return store.NewMemory() }},
		{name: "sqlite", open: func(t *testing.T) *store.Store {
			dsn := filepath.Join(t.TempDir(), "test.db")
			s, err := store.Open(store.Config{Driver: store.DriverSQLite, DSN: dsn})
			if err != nil {
				t.Fatalf("open sqlite: %v", err)
			}
			t.Cleanup(func() { _ = s.Close() })
			return s
		}},
	}
	if dsn := os.Getenv("TEST_POSTGRES_DSN"); dsn != "" {
		fs = append(fs, storeFactory{name: "postgres", open: func(t *testing.T) *store.Store {
			s, err := store.Open(store.Config{Driver: store.DriverPostgres, DSN: dsn})
			if err != nil {
				t.Fatalf("open postgres: %v", err)
			}
			t.Cleanup(func() { _ = s.Close() })
			return s
		}})
	}
	if dsn := os.Getenv("TEST_MYSQL_DSN"); dsn != "" {
		fs = append(fs, storeFactory{name: "mysql", open: func(t *testing.T) *store.Store {
			s, err := store.Open(store.Config{Driver: store.DriverMySQL, DSN: dsn})
			if err != nil {
				t.Fatalf("open mysql: %v", err)
			}
			t.Cleanup(func() { _ = s.Close() })
			return s
		}})
	}
	return fs
}

func TestStoreSuite(t *testing.T) {
	for _, f := range factories() {
		t.Run(f.name, func(t *testing.T) {
			t.Run("users", func(t *testing.T) { testUsers(t, f.open(t)) })
			t.Run("connections", func(t *testing.T) { testConnections(t, f.open(t)) })
			t.Run("credentials", func(t *testing.T) { testCredentials(t, f.open(t)) })
			t.Run("grants", func(t *testing.T) { testGrants(t, f.open(t)) })
			t.Run("credentialReference", func(t *testing.T) { testCredentialReference(t, f.open(t)) })
			t.Run("audit", func(t *testing.T) { testAudit(t, f.open(t)) })
			t.Run("policies", func(t *testing.T) { testPolicies(t, f.open(t)) })
			t.Run("recordings", func(t *testing.T) { testRecordings(t, f.open(t)) })
			t.Run("pluginStorage", func(t *testing.T) { testPluginStorage(t, f.open(t)) })
			t.Run("exactKeys", func(t *testing.T) { testExactKeys(t, f.open(t)) })
			if f.name != "memory" {
				t.Run("keyLengths", func(t *testing.T) { testKeyLengths(t, f.open(t)) })
			}
			t.Run("liveStateLeases", func(t *testing.T) { testLiveStateLeases(t, f.open(t)) })
			t.Run("downloadTickets", func(t *testing.T) { testDownloadTickets(t, f.open(t)) })
			t.Run("aiProviders", func(t *testing.T) { testAIProviders(t, f.open(t)) })
			t.Run("queryHistory", func(t *testing.T) { testQueryHistory(t, f.open(t)) })
			t.Run("savedQueries", func(t *testing.T) { testSavedQueries(t, f.open(t)) })
			t.Run("preferences", func(t *testing.T) { testPreferences(t, f.open(t)) })
			t.Run("aiMessagesDeleteFrom", func(t *testing.T) { testAIMessagesDeleteFrom(t, f.open(t)) })
		})
	}
}

func testUsers(t *testing.T, s *store.Store) {
	ctx := context.Background()
	u := &models.User{ID: "u1", Username: "alice", Email: "a@x", Roles: []models.Role{models.RoleAdmin}}
	if err := s.Users.Create(ctx, u, "hash1"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if n, _ := s.Users.Count(ctx); n != 1 {
		t.Errorf("count: want 1, got %d", n)
	}

	got, err := s.Users.GetByUsername(ctx, "alice")
	if err != nil || got.ID != "u1" || !got.HasRole(models.RoleAdmin) {
		t.Fatalf("get by username: %+v err=%v", got, err)
	}
	if h, _ := s.Users.GetPasswordHash(ctx, "u1"); h != "hash1" {
		t.Errorf("password hash: want hash1, got %q", h)
	}

	// Duplicate username rejected.
	if err := s.Users.Create(ctx, &models.User{ID: "u2", Username: "alice"}, "x"); err == nil {
		t.Error("duplicate username should be rejected")
	}

	got.Email = "alice@new"
	got.Roles = []models.Role{models.RoleOperator}
	if err := s.Users.Update(ctx, &got); err != nil {
		t.Fatalf("update: %v", err)
	}
	reloaded, _ := s.Users.GetByID(ctx, "u1")
	if reloaded.Email != "alice@new" || !reloaded.HasRole(models.RoleOperator) {
		t.Errorf("update not persisted: %+v", reloaded)
	}

	if err := s.Users.SetPasswordHash(ctx, "u1", "hash2"); err != nil {
		t.Fatalf("set password: %v", err)
	}
	if h, _ := s.Users.GetPasswordHash(ctx, "u1"); h != "hash2" {
		t.Errorf("password not rotated: %q", h)
	}
	reloaded, _ = s.Users.GetByID(ctx, "u1")
	if reloaded.SessionVersion != 1 {
		t.Errorf("session version after password rotation: want 1, got %d", reloaded.SessionVersion)
	}

	// Two-factor state round-trips: encrypted secret bytes, the enabled flag, and
	// the JSON-serialized recovery code hashes.
	secret := []byte{0x01, 0x02, 0x03, 0xff}
	hashes := []string{"hash-a", "hash-b"}
	if err := s.Users.SetTwoFactor(ctx, "u1", secret, true, hashes); err != nil {
		t.Fatalf("set two-factor: %v", err)
	}
	reloaded, _ = s.Users.GetByID(ctx, "u1")
	if !reloaded.TOTPEnabled || !bytes.Equal(reloaded.TOTPSecret, secret) ||
		!slices.Equal(reloaded.RecoveryCodeHashes, hashes) {
		t.Fatalf("two-factor not persisted: enabled=%v secret=%v hashes=%v",
			reloaded.TOTPEnabled, reloaded.TOTPSecret, reloaded.RecoveryCodeHashes)
	}

	when := time.Now().UTC().Truncate(time.Second)
	if err := s.Users.SetMFARemindedAt(ctx, "u1", &when); err != nil {
		t.Fatalf("set reminded: %v", err)
	}
	reloaded, _ = s.Users.GetByID(ctx, "u1")
	if reloaded.MFARemindedAt == nil || !reloaded.MFARemindedAt.UTC().Equal(when) {
		t.Errorf("reminded-at not persisted: %v", reloaded.MFARemindedAt)
	}

	// Disabling clears the secret and recovery codes.
	if err := s.Users.SetTwoFactor(ctx, "u1", nil, false, nil); err != nil {
		t.Fatalf("clear two-factor: %v", err)
	}
	reloaded, _ = s.Users.GetByID(ctx, "u1")
	if reloaded.TOTPEnabled || len(reloaded.TOTPSecret) != 0 || len(reloaded.RecoveryCodeHashes) != 0 {
		t.Errorf("two-factor not cleared: %+v", reloaded)
	}

	if err := s.Users.Delete(ctx, "u1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.Users.GetByID(ctx, "u1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("get deleted: want ErrNotFound, got %v", err)
	}
}

func testLiveStateLeases(t *testing.T, s *store.Store) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	lease := &models.LiveStateLease{
		Key:          "agent:c1",
		InstanceID:   "instance-a",
		InternalURL:  "http://a",
		InternalURLs: `["http://a","http://a2"]`,
		LeaseID:      "lease-a",
		ExpiresAt:    now.Add(time.Minute),
	}
	if _, err := s.LiveStateLeases.Claim(ctx, lease, false, now); err != nil {
		t.Fatalf("claim: %v", err)
	}
	other := &models.LiveStateLease{
		Key:          "agent:c1",
		InstanceID:   "instance-b",
		InternalURL:  "http://b",
		InternalURLs: `["http://b","http://b2"]`,
		LeaseID:      "lease-b",
		ExpiresAt:    now.Add(time.Minute),
	}
	if _, err := s.LiveStateLeases.Claim(ctx, other, false, now); !errors.Is(err, models.ErrConflict) {
		t.Fatalf("exclusive claim conflict: want ErrConflict, got %v", err)
	}
	got, err := s.LiveStateLeases.Claim(ctx, other, true, now)
	if err != nil {
		t.Fatalf("replace claim: %v", err)
	}
	if got.InstanceID != "instance-b" || got.LeaseID != "lease-b" {
		t.Fatalf("replace claim lease = %+v", got)
	}
	if got.InternalURLs != `["http://b","http://b2"]` {
		t.Fatalf("replace claim candidates = %q", got.InternalURLs)
	}
	ok, err := s.LiveStateLeases.PreferInternalURL(ctx, "agent:c1", "lease-a", "http://stale", now)
	if err != nil || ok {
		t.Fatalf("prefer stale lease should fail: ok=%v err=%v", ok, err)
	}
	ok, err = s.LiveStateLeases.PreferInternalURL(ctx, "agent:c1", "lease-b", "http://b2", now)
	if err != nil || !ok {
		t.Fatalf("prefer active lease URL: ok=%v err=%v", ok, err)
	}
	got, err = s.LiveStateLeases.Get(ctx, "agent:c1", now)
	if err != nil {
		t.Fatalf("get after prefer: %v", err)
	}
	if got.InternalURL != "http://b2" || got.InternalURLs != `["http://b","http://b2"]` {
		t.Fatalf("preferred lease URL = %+v", got)
	}
	expired := &models.LiveStateLease{
		Key:         "agent:expired",
		InstanceID:  "instance-old",
		InternalURL: "http://old",
		LeaseID:     "lease-old",
		ExpiresAt:   now.Add(-time.Second),
	}
	if _, err := s.LiveStateLeases.Claim(ctx, expired, false, now.Add(-time.Minute)); err != nil {
		t.Fatalf("claim expired lease: %v", err)
	}
	deleted, err := s.LiveStateLeases.DeleteExpired(ctx, now)
	if err != nil {
		t.Fatalf("delete expired leases: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("delete expired leases count = %d, want 1", deleted)
	}
	if _, err := s.LiveStateLeases.Get(ctx, "agent:expired", now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired lease should be gone: %v", err)
	}
	if _, err := s.LiveStateLeases.Get(ctx, "agent:c1", now); err != nil {
		t.Fatalf("active lease should remain: %v", err)
	}
	ok, err = s.LiveStateLeases.Renew(ctx, "agent:c1", "lease-b", now.Add(2*time.Minute), now)
	if err != nil || !ok {
		t.Fatalf("renew active lease: ok=%v err=%v", ok, err)
	}
	if ok, err := s.LiveStateLeases.Renew(ctx, "agent:c1", "lease-a", now.Add(2*time.Minute), now); err != nil || ok {
		t.Fatalf("renew old lease should fail: ok=%v err=%v", ok, err)
	}
	if err := s.LiveStateLeases.Release(ctx, "agent:c1", "lease-b"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := s.LiveStateLeases.Get(ctx, "agent:c1", now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("released lease: want ErrNotFound, got %v", err)
	}
}

func testConnections(t *testing.T, s *store.Store) {
	ctx := context.Background()
	c := &models.Connection{
		ID: "c1", Name: "prod-web", Protocol: "ssh", OwnerID: "u1", Transport: "direct",
		Config:  map[string]any{"host": "10.0.0.1", "port": float64(22)},
		Secrets: map[string][]byte{"password": []byte("ciphertext")},
	}
	if err := s.Connections.Create(ctx, c); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := s.Connections.Get(ctx, "c1")
	if err != nil || got.Config["host"] != "10.0.0.1" {
		t.Fatalf("get: %+v err=%v", got, err)
	}
	if string(got.Secrets["password"]) != "ciphertext" {
		t.Errorf("secrets ciphertext not round-tripped: %v", got.Secrets)
	}

	list, _ := s.Connections.ListByOwner(ctx, "u1")
	if len(list) != 1 {
		t.Errorf("list by owner: want 1, got %d", len(list))
	}
	if other, _ := s.Connections.ListByOwner(ctx, "nobody"); len(other) != 0 {
		t.Errorf("list by other owner: want 0, got %d", len(other))
	}

	got.Name = "prod-web-renamed"
	got.Environment = models.EnvironmentProd
	if err := s.Connections.Update(ctx, &got); err != nil {
		t.Fatalf("update: %v", err)
	}
	if reloaded, _ := s.Connections.Get(ctx, "c1"); reloaded.Name != "prod-web-renamed" || reloaded.Environment != models.EnvironmentProd {
		t.Errorf("update not persisted: %+v", reloaded)
	}
	if many, err := s.Connections.GetMany(ctx, []string{"c1", "missing"}); err != nil || len(many) != 1 || many[0].ID != "c1" {
		t.Errorf("get many: %+v err=%v", many, err)
	}

	folder := &models.ConnectionFolder{ID: "f1", UserID: "u1", Name: "Production", Color: "blue", SortOrder: 1}
	if err := s.ConnectionFolders.Create(ctx, folder); err != nil {
		t.Fatalf("folder create: %v", err)
	}
	childFolder := &models.ConnectionFolder{ID: "f2", UserID: "u1", ParentID: "f1", Name: "Databases", Color: "teal", SortOrder: 0}
	if err := s.ConnectionFolders.Create(ctx, childFolder); err != nil {
		t.Fatalf("child folder create: %v", err)
	}
	if err := s.ConnectionPlacements.Set(ctx, &models.ConnectionPlacement{
		UserID: "u1", ConnectionID: "c1", FolderID: "f1", SortOrder: 3,
	}); err != nil {
		t.Fatalf("placement set: %v", err)
	}
	folders, _ := s.ConnectionFolders.ListByUser(ctx, "u1")
	if len(folders) != 2 || !slices.ContainsFunc(folders, func(f models.ConnectionFolder) bool {
		return f.ID == "f2" && f.ParentID == "f1"
	}) {
		t.Fatalf("folders not listed: %+v", folders)
	}
	placements, _ := s.ConnectionPlacements.ListByUser(ctx, "u1")
	if len(placements) != 1 || placements[0].FolderID != "f1" || placements[0].SortOrder != 3 {
		t.Fatalf("placement not listed: %+v", placements)
	}
	if err := s.ConnectionPlacements.ClearFolder(ctx, "u1", "f1"); err != nil {
		t.Fatalf("clear folder: %v", err)
	}
	placements, _ = s.ConnectionPlacements.ListByUser(ctx, "u1")
	if placements[0].FolderID != "" {
		t.Fatalf("clear folder did not move placement to root: %+v", placements)
	}
	if err := s.ConnectionPlacements.Set(ctx, &models.ConnectionPlacement{
		UserID: "u1", ConnectionID: "c1", FolderID: "f1", SortOrder: 3,
	}); err != nil {
		t.Fatalf("placement set for move: %v", err)
	}
	if err := s.ConnectionPlacements.MoveFolder(ctx, "u1", "f1", "f2"); err != nil {
		t.Fatalf("move folder placements: %v", err)
	}
	placements, _ = s.ConnectionPlacements.ListByUser(ctx, "u1")
	if placements[0].FolderID != "f2" {
		t.Fatalf("move folder did not update placement: %+v", placements)
	}
	if err := s.ConnectionPlacements.SetFavorite(ctx, "u1", "c1", true); err != nil {
		t.Fatalf("set favourite: %v", err)
	}
	if err := s.ConnectionPlacements.Set(ctx, &models.ConnectionPlacement{UserID: "u1", ConnectionID: "c1", SortOrder: 7}); err != nil {
		t.Fatalf("placement set after favourite: %v", err)
	}
	placements, _ = s.ConnectionPlacements.ListByUser(ctx, "u1")
	if !placements[0].Favorite || placements[0].SortOrder != 7 || placements[0].FolderID != "" {
		t.Fatalf("favourite and layout must not clobber each other: %+v", placements)
	}
	if err := s.ConnectionPlacements.SetFavorite(ctx, "u2", "c1", true); err != nil {
		t.Fatalf("favourite without placement: %v", err)
	}
	if other, _ := s.ConnectionPlacements.ListByUser(ctx, "u2"); len(other) != 1 || !other[0].Favorite || other[0].SortOrder != 0 {
		t.Fatalf("favourite placement for a new user: %+v", other)
	}
	opened := time.Now().Add(-time.Hour)
	for _, user := range []string{"u1", "u2"} {
		rec := store.HealthRecord{Health: models.ConnectionHealthOK, Plugin: "ssh@1.0.0", At: time.Now(), SessionStart: opened}
		if ok, err := s.ConnectionPlacements.SetHealth(ctx, user, "c1", rec); err != nil || !ok {
			t.Fatalf("set health: %v %v", ok, err)
		}
	}
	if placements, _ = s.ConnectionPlacements.ListByUser(ctx, "u1"); placements[0].HealthPlugin != "ssh@1.0.0" || placements[0].Health != models.ConnectionHealthOK {
		t.Fatalf("health not stamped with its plugin: %+v", placements)
	}
	cleared := time.Now().Add(-time.Minute)
	if err := s.ConnectionPlacements.ClearHealth(ctx, "c1", cleared); err != nil {
		t.Fatalf("clear health: %v", err)
	}
	for _, user := range []string{"u1", "u2"} {
		p, _ := s.ConnectionPlacements.ListByUser(ctx, user)
		if p[0].Health != "" || p[0].HealthAt != nil || p[0].HealthPlugin != "" || !p[0].Favorite {
			t.Fatalf("clear health for %s: %+v (favourite and layout must survive)", user, p)
		}
	}
	stale := store.HealthRecord{Health: models.ConnectionHealthOK, Plugin: "ssh@1.0.0", At: time.Now(), SessionStart: opened}
	if ok, err := s.ConnectionPlacements.SetHealth(ctx, "u1", "c1", stale); err != nil || ok {
		t.Fatalf("a session opened before the clear recorded its health: %v %v", ok, err)
	}
	if p, _ := s.ConnectionPlacements.ListByUser(ctx, "u1"); p[0].Health != "" {
		t.Fatalf("stale health written: %+v", p)
	}
	fresh := store.HealthRecord{Health: models.ConnectionHealthError, Cause: "refused", Plugin: "ssh@1.0.0", At: time.Now(), SessionStart: time.Now()}
	if ok, err := s.ConnectionPlacements.SetHealth(ctx, "u1", "c1", fresh); err != nil || !ok {
		t.Fatalf("a session opened after the clear: %v %v", ok, err)
	}
	if p, _ := s.ConnectionPlacements.ListByUser(ctx, "u1"); p[0].Health != models.ConnectionHealthError || p[0].HealthCause != "refused" || !p[0].Favorite {
		t.Fatalf("fresh health not written: %+v", p)
	}

	if err := s.Connections.Delete(ctx, "c1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.Connections.Get(ctx, "c1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("get deleted: want ErrNotFound, got %v", err)
	}
}

func testPluginStorage(t *testing.T, s *store.Store) {
	ctx := context.Background()
	scope := store.PluginStorageFilter{
		Collection:   "snippets",
		Plugin:       "ssh",
		OwnerID:      "u1",
		ConnectionID: "c1",
	}
	baseTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	item := &models.PluginStorageItem{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: scope.ConnectionID,
		OwnerID:      scope.OwnerID,
		ItemKey:      "prod/restart",
		Value:        []byte("systemctl restart app"),
		ContentType:  "text/plain",
		Metadata:     map[string]string{"name": "Restart app"},
		CreatedAt:    baseTime,
		UpdatedAt:    baseTime.Add(time.Minute),
	}
	if err := s.PluginStorage.Put(ctx, nil); !errors.Is(err, models.ErrInvalidInput) {
		t.Fatalf("put nil: want ErrInvalidInput, got %v", err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*models.PluginStorageItem)
	}{
		{name: "collection", mutate: func(i *models.PluginStorageItem) { i.Collection = "" }},
		{name: "plugin", mutate: func(i *models.PluginStorageItem) { i.Plugin = "" }},
		{name: "connection", mutate: func(i *models.PluginStorageItem) { i.ConnectionID = "" }},
		{name: "owner", mutate: func(i *models.PluginStorageItem) { i.OwnerID = "" }},
		{name: "key", mutate: func(i *models.PluginStorageItem) { i.ItemKey = "" }},
	} {
		t.Run("invalid_"+tc.name, func(t *testing.T) {
			invalid := *item
			tc.mutate(&invalid)
			if err := s.PluginStorage.Put(ctx, &invalid); !errors.Is(err, models.ErrInvalidInput) {
				t.Fatalf("put invalid %s: want ErrInvalidInput, got %v", tc.name, err)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		filter store.PluginStorageFilter
	}{
		{name: "empty", filter: store.PluginStorageFilter{}},
		{name: "collection", filter: store.PluginStorageFilter{Plugin: scope.Plugin, OwnerID: scope.OwnerID}},
		{name: "plugin", filter: store.PluginStorageFilter{Collection: scope.Collection, OwnerID: scope.OwnerID}},
		{name: "owner", filter: store.PluginStorageFilter{Collection: scope.Collection, Plugin: scope.Plugin}},
		{name: "get_key", filter: store.PluginStorageFilter{Collection: scope.Collection, Plugin: scope.Plugin, OwnerID: scope.OwnerID}},
		{name: "negative_limit", filter: store.PluginStorageFilter{Collection: scope.Collection, Plugin: scope.Plugin, OwnerID: scope.OwnerID, Limit: -1}},
		{name: "negative_offset", filter: store.PluginStorageFilter{Collection: scope.Collection, Plugin: scope.Plugin, OwnerID: scope.OwnerID, Offset: -1}},
	} {
		t.Run("invalid_filter_"+tc.name, func(t *testing.T) {
			if _, err := s.PluginStorage.Get(ctx, tc.filter); !errors.Is(err, models.ErrInvalidInput) {
				t.Fatalf("get invalid filter %s: want ErrInvalidInput, got %v", tc.name, err)
			}
			if tc.name != "get_key" {
				if _, err := s.PluginStorage.List(ctx, tc.filter); !errors.Is(err, models.ErrInvalidInput) {
					t.Fatalf("list invalid filter %s: want ErrInvalidInput, got %v", tc.name, err)
				}
				if err := s.PluginStorage.Delete(ctx, tc.filter); !errors.Is(err, models.ErrInvalidInput) {
					t.Fatalf("delete invalid filter %s: want ErrInvalidInput, got %v", tc.name, err)
				}
			}
		})
	}
	if err := s.PluginStorage.Put(ctx, item); err != nil {
		t.Fatalf("put: %v", err)
	}
	got, err := s.PluginStorage.Get(ctx, store.PluginStorageFilter{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: scope.ConnectionID,
		OwnerID:      scope.OwnerID,
		Key:          "prod/restart",
	})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if string(got.Value) != "systemctl restart app" || got.Metadata["name"] != "Restart app" {
		t.Fatalf("stored item mismatch: %+v", got)
	}

	otherOwner := *item
	otherOwner.OwnerID = "u2"
	otherOwner.Value = []byte("other")
	if err := s.PluginStorage.Put(ctx, &otherOwner); err != nil {
		t.Fatalf("put other owner: %v", err)
	}
	if _, err := s.PluginStorage.Get(ctx, store.PluginStorageFilter{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: scope.ConnectionID,
		OwnerID:      scope.OwnerID,
		Key:          "missing",
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get missing: want ErrNotFound, got %v", err)
	}

	second := *item
	second.ItemKey = "prod/status"
	second.Value = []byte("systemctl status app")
	second.Metadata = map[string]string{"name": "Status app"}
	second.CreatedAt = baseTime.Add(2 * time.Hour)
	second.UpdatedAt = baseTime.Add(3 * time.Hour)
	if err := s.PluginStorage.Put(ctx, &second); err != nil {
		t.Fatalf("put second: %v", err)
	}
	specialPrefix := *item
	specialPrefix.ItemKey = `prod/%_!\literal`
	specialPrefix.Value = []byte("literal wildcard")
	specialPrefix.Metadata = map[string]string{"name": "Literal wildcard"}
	specialPrefix.CreatedAt = baseTime.Add(4 * time.Hour)
	specialPrefix.UpdatedAt = baseTime.Add(5 * time.Hour)
	if err := s.PluginStorage.Put(ctx, &specialPrefix); err != nil {
		t.Fatalf("put special prefix: %v", err)
	}
	rows, err := s.PluginStorage.List(ctx, store.PluginStorageFilter{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: scope.ConnectionID,
		OwnerID:      scope.OwnerID,
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 3 || rows[0].ItemKey != `prod/%_!\literal` || rows[1].ItemKey != "prod/restart" || rows[2].ItemKey != "prod/status" {
		t.Fatalf("unexpected filtered rows: %+v", rows)
	}

	rows, err = s.PluginStorage.List(ctx, store.PluginStorageFilter{
		Collection:  scope.Collection,
		Plugin:      scope.Plugin,
		OwnerID:     scope.OwnerID,
		KeyPrefix:   "prod/re",
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("list filtered: %v", err)
	}
	if len(rows) != 1 || rows[0].ItemKey != "prod/restart" {
		t.Fatalf("unexpected list filter rows: %+v", rows)
	}

	rows, err = s.PluginStorage.List(ctx, store.PluginStorageFilter{
		Collection:    scope.Collection,
		Plugin:        scope.Plugin,
		OwnerID:       scope.OwnerID,
		Keys:          []string{"prod/status", "missing"},
		CreatedAfter:  baseTime.Add(time.Hour),
		CreatedBefore: baseTime.Add(3 * time.Hour),
		UpdatedAfter:  baseTime.Add(2 * time.Hour),
		UpdatedBefore: baseTime.Add(4 * time.Hour),
	})
	if err != nil {
		t.Fatalf("list key set/time range: %v", err)
	}
	if len(rows) != 1 || rows[0].ItemKey != "prod/status" {
		t.Fatalf("unexpected key set/time range rows: %+v", rows)
	}

	rows, err = s.PluginStorage.List(ctx, store.PluginStorageFilter{
		Collection: scope.Collection,
		Plugin:     scope.Plugin,
		OwnerID:    scope.OwnerID,
		KeyPrefix:  `prod/%_!\`,
	})
	if err != nil {
		t.Fatalf("list literal prefix: %v", err)
	}
	if len(rows) != 1 || rows[0].ItemKey != `prod/%_!\literal` {
		t.Fatalf("prefix should be literal, got %+v", rows)
	}

	rows, err = s.PluginStorage.List(ctx, store.PluginStorageFilter{
		Collection: scope.Collection,
		Plugin:     scope.Plugin,
		OwnerID:    scope.OwnerID,
		Limit:      1,
		Offset:     1,
	})
	if err != nil {
		t.Fatalf("list limit/offset: %v", err)
	}
	if len(rows) != 1 || rows[0].ItemKey != "prod/restart" {
		t.Fatalf("unexpected limit/offset rows: %+v", rows)
	}

	item.Value = []byte("updated")
	item.Metadata = map[string]string{"name": "Updated"}
	if err := s.PluginStorage.Put(ctx, item); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, err = s.PluginStorage.Get(ctx, store.PluginStorageFilter{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: scope.ConnectionID,
		OwnerID:      scope.OwnerID,
		Key:          "prod/restart",
	})
	if err != nil {
		t.Fatalf("get updated: %v", err)
	}
	if string(got.Value) != "updated" || got.Metadata["name"] != "Updated" {
		t.Fatalf("updated item mismatch: %+v", got)
	}

	if err := s.PluginStorage.Delete(ctx, store.PluginStorageFilter{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: scope.ConnectionID,
		OwnerID:      scope.OwnerID,
		Key:          "prod/restart",
	}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.PluginStorage.Get(ctx, store.PluginStorageFilter{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: scope.ConnectionID,
		OwnerID:      scope.OwnerID,
		Key:          "prod/restart",
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get deleted: want ErrNotFound, got %v", err)
	}
	if err := s.PluginStorage.Delete(ctx, store.PluginStorageFilter{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: scope.ConnectionID,
		OwnerID:      scope.OwnerID,
	}); err != nil {
		t.Fatalf("delete remaining scope: %v", err)
	}
	rows, err = s.PluginStorage.List(ctx, store.PluginStorageFilter{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: scope.ConnectionID,
		OwnerID:      scope.OwnerID,
	})
	if err != nil {
		t.Fatalf("list after scope delete: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("scope delete left rows: %+v", rows)
	}

	shared := &models.PluginStorageItem{
		Collection:   scope.Collection,
		Plugin:       scope.Plugin,
		ConnectionID: "c2",
		OwnerID:      scope.OwnerID,
		ItemKey:      "global/profile",
		Value:        []byte("shared"),
	}
	if err := s.PluginStorage.Put(ctx, shared); err != nil {
		t.Fatalf("put user-scoped: %v", err)
	}
	rows, err = s.PluginStorage.List(ctx, store.PluginStorageFilter{
		Collection: scope.Collection,
		Plugin:     scope.Plugin,
		OwnerID:    scope.OwnerID,
	})
	if err != nil {
		t.Fatalf("list user-scoped: %v", err)
	}
	if len(rows) != 1 || rows[0].ItemKey != "global/profile" {
		t.Fatalf("user-scoped filter should cross connection dimension: %+v", rows)
	}
	duplicate := *shared
	duplicate.ConnectionID = "c3"
	if err := s.PluginStorage.Put(ctx, &duplicate); err != nil {
		t.Fatalf("put duplicate user-scoped key: %v", err)
	}
	userKey := store.PluginStorageFilter{
		Collection: scope.Collection,
		Plugin:     scope.Plugin,
		OwnerID:    scope.OwnerID,
		Key:        "global/profile",
	}
	if _, err := s.PluginStorage.Get(ctx, userKey); !errors.Is(err, models.ErrConflict) {
		t.Fatalf("ambiguous user-scoped get: want ErrConflict, got %v", err)
	}
	if err := s.PluginStorage.Delete(ctx, userKey); !errors.Is(err, models.ErrConflict) {
		t.Fatalf("ambiguous user-scoped delete: want ErrConflict, got %v", err)
	}
}

func testCredentials(t *testing.T, s *store.Store) {
	ctx := context.Background()
	cr := &models.Credential{
		ID: "cr1", Name: "ops key", Kind: "ssh_private_key", OwnerID: "u1",
		Values: map[string]string{"username": "ops"}, Protocols: []string{"ssh"}, EncryptedValues: []byte("enc-key"),
	}
	if err := s.Credentials.Create(ctx, cr); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := s.Credentials.Get(ctx, "cr1")
	if err != nil || string(got.EncryptedValues) != "enc-key" {
		t.Fatalf("get: %+v err=%v", got, err)
	}
	if sum := got.Summary(); len(sum.Protocols) != 1 || sum.Protocols[0] != "ssh" || sum.Values["username"] != "ops" {
		t.Errorf("summary protocols: %+v", sum)
	}
	list, _ := s.Credentials.ListByOwner(ctx, "u1")
	if len(list) != 1 {
		t.Errorf("list: want 1, got %d", len(list))
	}
	if err := s.Credentials.Delete(ctx, "cr1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

func testGrants(t *testing.T, s *store.Store) {
	ctx := context.Background()
	g := &models.Grant{ID: "g1", ConnectionID: "c1", SubjectID: "u2", Access: models.AccessView}
	if err := s.Grants.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Duplicate (same connection + subject) rejected by the unique index.
	if err := s.Grants.Create(ctx, &models.Grant{ID: "g2", ConnectionID: "c1", SubjectID: "u2", Access: models.AccessView}); err == nil {
		t.Error("duplicate grant should be rejected")
	}
	got, err := s.Grants.Get(ctx, "c1", "u2")
	if err != nil || got.Access != models.AccessView {
		t.Fatalf("get: %+v err=%v", got, err)
	}
	if byConn, _ := s.Grants.ListByConnection(ctx, "c1"); len(byConn) != 1 {
		t.Errorf("by connection: want 1, got %d", len(byConn))
	}
	if byConns, _ := s.Grants.ListByConnections(ctx, []string{"c1", "c9"}); len(byConns) != 1 || byConns[0].ID != "g1" {
		t.Errorf("by connections: %+v", byConns)
	}
	if bySub, _ := s.Grants.ListBySubject(ctx, "u2"); len(bySub) != 1 {
		t.Errorf("by subject: want 1, got %d", len(bySub))
	}
	if err := s.Grants.Delete(ctx, "g1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

// testCredentialReference proves a connection can point at a reusable credential
// (view-grant present) without duplicating the secret material.
func testCredentialReference(t *testing.T, s *store.Store) {
	ctx := context.Background()
	cr := &models.Credential{ID: "cr-shared", Name: "shared", Kind: "ssh_password", OwnerID: "owner", EncryptedValues: []byte("enc")}
	if err := s.Credentials.Create(ctx, cr); err != nil {
		t.Fatalf("create credential: %v", err)
	}
	conn := &models.Connection{
		ID: "c-ref", Name: "ref", Protocol: "ssh", OwnerID: "other", Transport: "direct",
		Config: map[string]any{"credential_id": "cr-shared"},
	}
	if err := s.Connections.Create(ctx, conn); err != nil {
		t.Fatalf("create connection: %v", err)
	}
	// The connection references the credential by id only — no secret copied.
	got, _ := s.Connections.Get(ctx, "c-ref")
	if got.Config["credential_id"] != "cr-shared" {
		t.Fatalf("connection does not reference credential: %+v", got.Config)
	}
	if len(got.Secrets) != 0 {
		t.Errorf("referencing connection should carry no inline secret, got %v", got.Secrets)
	}

	// A view-grant lets "other" connect through it; readback of the value is never
	// offered by the store API (only Get returns ciphertext to the service layer).
	if err := s.CredentialGrants.Create(ctx, &models.CredentialGrant{ID: "cg1", CredentialID: "cr-shared", SubjectID: "other", Access: models.AccessView}); err != nil {
		t.Fatalf("create credential grant: %v", err)
	}
	has, _ := s.CredentialGrants.Has(ctx, "cr-shared", "other")
	if !has {
		t.Error("expected credential view-grant for subject")
	}
}

func testAudit(t *testing.T, s *store.Store) {
	ctx := context.Background()
	now := time.Now()
	for i := range 3 {
		e := &models.AuditEntry{
			ID: "a" + string(rune('0'+i)), Time: now.Add(time.Duration(i) * time.Second),
			UserID: "u1", Username: "alice", Event: "vm.start", ConnectionID: "c1",
			RouteID: "proxmox.vm.start", Risk: "write", Result: models.AuditAllowed,
			Params: map[string]string{"vmid": "101"}, RemoteAddr: "203.0.113." + string(rune('1'+i)),
		}
		if err := s.Audit.Append(ctx, e); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	all, err := s.Audit.List(ctx, store.AuditFilter{ConnectionID: "c1"})
	if err != nil || len(all) != 3 {
		t.Fatalf("list: got %d err=%v", len(all), err)
	}
	// Newest first.
	if !all[0].Time.After(all[1].Time) {
		t.Errorf("audit not ordered newest-first")
	}
	limited, _ := s.Audit.List(ctx, store.AuditFilter{UserID: "u1", Limit: 2})
	if len(limited) != 2 {
		t.Errorf("limit: want 2, got %d", len(limited))
	}
	filter := store.AuditFilter{
		UserID: "u1", Event: "START", RemoteAddr: "203.0.113.2",
		Risk: "write", Result: string(models.AuditAllowed),
		Since: now.Add(500 * time.Millisecond), Until: now.Add(2500 * time.Millisecond),
	}
	filtered, err := s.Audit.List(ctx, filter)
	if err != nil || len(filtered) != 1 || filtered[0].ID != "a1" {
		t.Fatalf("filtered audit: got %#v err=%v", filtered, err)
	}
	total, err := s.Audit.Count(ctx, filter)
	if err != nil || total != 1 {
		t.Fatalf("filtered audit count: got %d err=%v", total, err)
	}
	removed, err := s.Audit.DeleteBefore(ctx, now.Add(1500*time.Millisecond))
	if err != nil {
		t.Fatalf("delete before: %v", err)
	}
	if removed != 2 {
		t.Errorf("delete before removed: want 2, got %d", removed)
	}
	remaining, _ := s.Audit.List(ctx, store.AuditFilter{ConnectionID: "c1"})
	if len(remaining) != 1 || remaining[0].ID != "a2" {
		t.Errorf("delete before remaining: %+v", remaining)
	}
}

func testRecordings(t *testing.T, s *store.Store) {
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)

	r := &models.Recording{
		ID: "rec1", UserID: "u1", Username: "alice", ConnectionID: "c1", ConnectionName: "prod",
		Protocol: "ssh", RouteID: "ssh.shell", StreamID: "ssh.shell", Class: "terminal",
		Format: "asciicast_v2", Authoritative: true, Status: models.RecordingActive,
		StartedAt: now, StorageKey: "c1/rec1.cast",
	}
	if err := s.Recordings.Create(ctx, r); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := s.Recordings.Get(ctx, "rec1")
	if err != nil || got.Format != "asciicast_v2" || got.Class != "terminal" || !got.Authoritative {
		t.Fatalf("get round-trip: %+v err=%v", got, err)
	}

	ended := now.Add(5 * time.Second)
	got.Status = models.RecordingFinalized
	got.EndedAt = &ended
	got.Size = 4096
	got.Checksum = "abc123"
	got.Truncated = true
	got.ExpiresAt = &past
	if err := s.Recordings.Update(ctx, &got); err != nil {
		t.Fatalf("update: %v", err)
	}
	reloaded, _ := s.Recordings.Get(ctx, "rec1")
	if reloaded.Status != models.RecordingFinalized || reloaded.Size != 4096 || reloaded.Checksum != "abc123" || !reloaded.Truncated {
		t.Fatalf("update not persisted: %+v", reloaded)
	}

	// A second, non-expired recording for another user/connection.
	if err := s.Recordings.Create(ctx, &models.Recording{
		ID: "rec2", UserID: "u2", ConnectionID: "c2", Protocol: "ssh", Class: "terminal",
		Format: "asciicast_v2", Status: models.RecordingFinalized, StartedAt: now.Add(time.Minute),
		ExpiresAt: &future, StorageKey: "c2/rec2.cast",
	}); err != nil {
		t.Fatalf("create rec2: %v", err)
	}

	// Filter by user.
	if mine, _ := s.Recordings.List(ctx, store.RecordingFilter{UserID: "u1"}); len(mine) != 1 || mine[0].ID != "rec1" {
		t.Fatalf("filter by user: %+v", mine)
	}
	// Filter by connection.
	if byConn, _ := s.Recordings.List(ctx, store.RecordingFilter{ConnectionID: "c2"}); len(byConn) != 1 || byConn[0].ID != "rec2" {
		t.Fatalf("filter by connection: %+v", byConn)
	}
	// Expiry filter selects only the past-due one.
	expired, _ := s.Recordings.List(ctx, store.RecordingFilter{ExpiredBefore: now})
	if len(expired) != 1 || expired[0].ID != "rec1" {
		t.Fatalf("expired filter: want [rec1], got %+v", expired)
	}

	if err := s.Recordings.Delete(ctx, "rec1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.Recordings.Get(ctx, "rec1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("get deleted: want ErrNotFound, got %v", err)
	}
}

func testPolicies(t *testing.T, s *store.Store) {
	ctx := context.Background()
	rule := &models.PolicyRule{
		ID: "p1", Role: "auditor", Permission: "audit.read", Risk: "safe", CreatedAt: time.Now(),
	}
	if err := s.Policies.Create(ctx, rule); err != nil {
		t.Fatalf("create: %v", err)
	}
	list, err := s.Policies.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].Role != "auditor" || list[0].Permission != "audit.read" || list[0].Risk != "safe" {
		t.Fatalf("unexpected policies: %+v", list)
	}
	if err := s.Policies.Delete(ctx, "p1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	list, _ = s.Policies.List(ctx)
	if len(list) != 0 {
		t.Fatalf("delete did not remove policy: %+v", list)
	}
}

func testAIProviders(t *testing.T, s *store.Store) {
	ctx := context.Background()
	p := &models.AIProviderConfig{
		ID: "p1", OwnerID: "u1", Kind: models.AIProviderOpenAICompat, Name: "Local",
		BaseURL: "http://127.0.0.1:11434/v1", Model: "llama3", APIKeyCiphertext: []byte("enc-key"),
	}
	if err := s.AIProviders.Create(ctx, p); err != nil {
		t.Fatalf("create: %v", err)
	}

	// Update must persist zero values too, so switching to a vendor kind clears
	// the custom base URL instead of leaving the old one behind.
	p.Kind = models.AIProviderOpenAI
	p.Name = "OpenAI"
	p.BaseURL = ""
	p.Model = "gpt-4o"
	p.UpdatedAt = time.Now()
	if err := s.AIProviders.Update(ctx, p); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, err := s.AIProviders.Get(ctx, "p1")
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if got.BaseURL != "" || got.Kind != models.AIProviderOpenAI || got.Model != "gpt-4o" || got.Name != "OpenAI" {
		t.Errorf("after update: %+v", got)
	}
	if string(got.APIKeyCiphertext) != "enc-key" {
		t.Errorf("api key ciphertext changed: %q", got.APIKeyCiphertext)
	}

	if list, _ := s.AIProviders.ListByOwner(ctx, "u1"); len(list) != 1 {
		t.Errorf("list by owner: want 1, got %d", len(list))
	}
	if err := s.AIProviders.Update(ctx, &models.AIProviderConfig{ID: "missing"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("update missing: want ErrNotFound, got %v", err)
	}
	if err := s.AIProviders.Delete(ctx, "p1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

func testAIMessagesDeleteFrom(t *testing.T, s *store.Store) {
	ctx := context.Background()
	for i, role := range []string{"user", "assistant", "user", "assistant"} {
		if err := s.AIMessages.Append(ctx, &models.AIMessage{ID: "m" + string(rune('0'+i)), ConversationID: "cv", Seq: -1, Role: role}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AIMessages.Append(ctx, &models.AIMessage{ID: "other", ConversationID: "cv2", Seq: -1, Role: "user"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AIMessages.DeleteFrom(ctx, "cv", 3); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.AIMessages.Count(ctx, "cv"); n != 3 {
		t.Fatalf("count after DeleteFrom = %d, want 3", n)
	}
	if n, _ := s.AIMessages.Count(ctx, "cv2"); n != 1 {
		t.Fatalf("DeleteFrom touched another conversation: %d", n)
	}
	last, err := s.AIMessages.LastWithRole(ctx, "cv", "user")
	if err != nil || last.ID != "m2" {
		t.Fatalf("LastWithRole(user) = %q, %v; want m2", last.ID, err)
	}
	if _, err := s.AIMessages.LastWithRole(ctx, "cv", "tool"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("LastWithRole(tool) err = %v, want ErrNotFound", err)
	}
	m := &models.AIMessage{ID: "m4", ConversationID: "cv", Seq: -1, Role: "assistant"}
	if err := s.AIMessages.Append(ctx, m); err != nil || m.Seq != 3 {
		t.Fatalf("next append seq = %d, %v; want 3", m.Seq, err)
	}
}

// Keys compare exactly on every backend: MySQL's default collations would fold
// case and accents and MariaDB's would ignore trailing spaces, so one user or
// item could overwrite or answer for another.
func testExactKeys(t *testing.T, s *store.Store) {
	ctx := context.Background()
	for i, name := range []string{"Alice", "alice", "émile", "emile"} {
		u := &models.User{ID: fmt.Sprintf("exact-u%d", i), Username: name}
		if err := s.Users.Create(ctx, u, "h"); err != nil {
			t.Fatalf("create %q: %v", name, err)
		}
	}
	if _, err := s.Users.GetByUsername(ctx, "ALICE"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ALICE must not find Alice, got %v", err)
	}
	if got, err := s.Users.GetByUsername(ctx, "emile"); err != nil || got.ID != "exact-u3" {
		t.Fatalf("emile must find only emile: %+v %v", got, err)
	}

	keys := []string{"Key", "key", "é", "e", "a", "a "}
	for _, k := range keys {
		item := &models.PluginStorageItem{
			Collection: "exact", Plugin: "ssh", ConnectionID: "c1", OwnerID: "u1",
			ItemKey: k, Value: []byte(k),
		}
		if err := s.PluginStorage.Put(ctx, item); err != nil {
			t.Fatalf("put %q: %v", k, err)
		}
	}
	scope := store.PluginStorageFilter{Collection: "exact", Plugin: "ssh", ConnectionID: "c1", OwnerID: "u1"}
	rows, err := s.PluginStorage.List(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(keys) {
		t.Fatalf("want %d distinct items, got %d: %+v", len(keys), len(rows), rows)
	}
	for prefix, want := range map[string]string{"Ke": "Key", "ke": "key"} {
		f := scope
		f.KeyPrefix = prefix
		got, err := s.PluginStorage.List(ctx, f)
		if err != nil || len(got) != 1 || got[0].ItemKey != want {
			t.Fatalf("prefix %q must match only %q, got %+v %v", prefix, want, got, err)
		}
	}
	for _, k := range keys {
		f := scope
		f.Key = k
		got, err := s.PluginStorage.Get(ctx, f)
		if err != nil || got.ItemKey != k || string(got.Value) != k {
			t.Fatalf("get %q: %q=%q %v", k, got.ItemKey, got.Value, err)
		}
	}
}

// A server left in a lax sql_mode would truncate an over-long value into a
// key it shares with another; the store forces strict mode so it is refused.
func TestMySQLRefusesOverLongValuesOnALaxServer(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	s, err := store.Open(store.Config{Driver: store.DriverMySQL, DSN: dsn + sep + "sql_mode=%27%27"})
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	long := strings.Repeat("x", 300)
	if err := s.Users.Create(context.Background(), &models.User{ID: "lax-u1", Username: long}, "h"); err == nil {
		t.Fatal("a 300-character username must be refused, not truncated")
	}
}

// A key-column value longer than its MySQL column is refused as invalid input
// on every SQL backend, through struct writes and map updates alike.
func testKeyLengths(t *testing.T, s *store.Store) {
	ctx := context.Background()
	long := strings.Repeat("n", 192)
	p := &models.AIProviderConfig{ID: "kl-p1", OwnerID: "kl-owner", Kind: models.AIProviderOpenAI, Name: long}
	if err := s.AIProviders.Create(ctx, p); !errors.Is(err, models.ErrInvalidInput) {
		t.Fatalf("create with a 192-character name: want invalid input, got %v", err)
	}
	p.Name = strings.Repeat("é", 191)
	if err := s.AIProviders.Create(ctx, p); err != nil {
		t.Fatalf("a name at the limit, counted in characters, must be stored: %v", err)
	}
	p.Name = long
	if err := s.AIProviders.Update(ctx, p); !errors.Is(err, models.ErrInvalidInput) {
		t.Fatalf("update to a 192-character name: want invalid input, got %v", err)
	}
	if err := s.Preferences.Set(ctx, &models.Preference{UserID: "kl-user", Key: long, Value: "v"}); !errors.Is(err, models.ErrInvalidInput) {
		t.Fatalf("preference with a 192-character key: want invalid input, got %v", err)
	}
	if err := s.ConnectionPlacements.Set(ctx, &models.ConnectionPlacement{UserID: "kl-user", ConnectionID: "kl-c1", FolderID: "f1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ConnectionPlacements.MoveFolder(ctx, "kl-user", "f1", long); !errors.Is(err, models.ErrInvalidInput) {
		t.Fatalf("map update to a 192-character folder: want invalid input, got %v", err)
	}
	testLegacyLongKeyStaysUpdatable(t, s)
}

func testLegacyLongKeyStaysUpdatable(t *testing.T, s *store.Store) {
	ctx := context.Background()
	raw := store.RawDB(s)
	if raw.Name() == "mysql" {
		return
	}
	if err := s.Users.Create(ctx, &models.User{ID: "kl-legacy", Username: "kl-legacy"}, "h"); err != nil {
		t.Fatal(err)
	}
	legacy := strings.Repeat("l", 200)
	if err := raw.Exec("UPDATE users SET username = ? WHERE id = ?", legacy, "kl-legacy").Error; err != nil {
		t.Fatal(err)
	}
	u, err := s.Users.GetByID(ctx, "kl-legacy")
	if err != nil {
		t.Fatal(err)
	}
	u.Disabled = true
	if err := s.Users.Update(ctx, &u); err != nil {
		t.Fatalf("disabling a user stored before the limit must work: %v", err)
	}
	if got, _ := s.Users.GetByID(ctx, "kl-legacy"); !got.Disabled || got.Username != legacy {
		t.Fatalf("legacy user after update = %+v", got)
	}
	u.Username = strings.Repeat("m", 200)
	if err := s.Users.Update(ctx, &u); !errors.Is(err, models.ErrInvalidInput) {
		t.Fatalf("renaming to a new over-long name: want invalid input, got %v", err)
	}
}

func testDownloadTickets(t *testing.T, s *store.Store) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	ticket := &models.DownloadTicket{
		TicketHash: "h1", Purpose: "export_ticket", UserID: "u1", ConnectionID: "c1", RouteID: "r.export", Session: "sid",
		Params: map[string]string{"root": "/srv"}, Body: []byte(`{"paths":["/a"]}`),
		ExpiresAt: now.Add(time.Minute),
	}
	if err := s.DownloadTickets.Create(ctx, ticket, now); err != nil {
		t.Fatal(err)
	}
	got, err := s.DownloadTickets.Take(ctx, "h1", now)
	if err != nil {
		t.Fatal(err)
	}
	if got.UserID != "u1" || got.Purpose != "export_ticket" || got.Session != "sid" || got.RouteID != "r.export" || got.Params["root"] != "/srv" || string(got.Body) != `{"paths":["/a"]}` {
		t.Fatalf("taken ticket = %+v", got)
	}
	if _, err := s.DownloadTickets.Take(ctx, "h1", now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a ticket is single use: second take = %v", err)
	}

	expired := &models.DownloadTicket{TicketHash: "h2", UserID: "u1", ConnectionID: "c1", RouteID: "r", ExpiresAt: now.Add(time.Second)}
	if err := s.DownloadTickets.Create(ctx, expired, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DownloadTickets.Take(ctx, "h2", now.Add(time.Second)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an expired ticket must not be taken: %v", err)
	}

	race := &models.DownloadTicket{TicketHash: "h3", UserID: "u1", ConnectionID: "c1", RouteID: "r", ExpiresAt: now.Add(time.Minute)}
	if err := s.DownloadTickets.Create(ctx, race, now); err != nil {
		t.Fatal(err)
	}
	wins := make(chan bool, 8)
	for range 8 {
		go func() {
			_, err := s.DownloadTickets.Take(ctx, "h3", now)
			wins <- err == nil
		}()
	}
	n := 0
	for range 8 {
		if <-wins {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("concurrent takes of one ticket: %d succeeded, want exactly 1", n)
	}

	open := &models.DownloadTicket{TicketHash: "h4", Purpose: "download_ticket", UserID: "u9", ConnectionID: "c1", RouteID: "r", ExpiresAt: now.Add(time.Minute)}
	stale := &models.DownloadTicket{TicketHash: "h5", Purpose: "download_ticket", UserID: "u9", ConnectionID: "c1", RouteID: "r", ExpiresAt: now.Add(time.Second)}
	for _, tk := range []*models.DownloadTicket{open, stale} {
		if err := s.DownloadTickets.Create(ctx, tk, now); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.DownloadTickets.CountOpen(ctx, "u9", now.Add(2*time.Second)); err != nil || n != 1 {
		t.Fatalf("open tickets = %d %v, want only the unexpired one", n, err)
	}
	if err := s.DownloadTickets.DeleteExpired(ctx, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DownloadTickets.Take(ctx, "h5", now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an expired ticket must be purged with its body: %v", err)
	}
	if got, err := s.DownloadTickets.Take(ctx, "h4", now); err != nil || got.UserID != "u9" {
		t.Fatalf("the purge must keep a live ticket: %+v %v", got, err)
	}
}
