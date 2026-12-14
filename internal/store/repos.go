package store

import (
	"context"
	"errors"
	"hash/fnv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/charlesng35/shellcn/internal/models"
)

// normNotFound maps GORM's record-not-found to the store sentinel.
func normNotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// rowsOrNotFound returns ErrNotFound when an update/delete matched no row.
func rowsOrNotFound(res *gorm.DB) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

type gormUserStore struct{ db *gorm.DB }

func (s *gormUserStore) Create(ctx context.Context, u *models.User, passwordHash string) error {
	row := *u
	row.PasswordHash = passwordHash
	return s.db.WithContext(ctx).Create(&row).Error
}

func (s *gormUserStore) GetByID(ctx context.Context, id string) (models.User, error) {
	var u models.User
	if err := s.db.WithContext(ctx).First(&u, "id = ?", id).Error; err != nil {
		return models.User{}, normNotFound(err)
	}
	u.PasswordHash = ""
	return u, nil
}

func (s *gormUserStore) GetByUsername(ctx context.Context, username string) (models.User, error) {
	var u models.User
	if err := s.db.WithContext(ctx).First(&u, "username = ?", username).Error; err != nil {
		return models.User{}, normNotFound(err)
	}
	u.PasswordHash = ""
	return u, nil
}

func (s *gormUserStore) GetByEmail(ctx context.Context, email string) (models.User, error) {
	if email == "" {
		return models.User{}, ErrNotFound
	}
	var u models.User
	if err := s.db.WithContext(ctx).First(&u, "email = ?", email).Error; err != nil {
		return models.User{}, normNotFound(err)
	}
	u.PasswordHash = ""
	return u, nil
}

func (s *gormUserStore) GetPasswordHash(ctx context.Context, userID string) (string, error) {
	var u models.User
	if err := s.db.WithContext(ctx).Select("password_hash").First(&u, "id = ?", userID).Error; err != nil {
		return "", normNotFound(err)
	}
	return u.PasswordHash, nil
}

func (s *gormUserStore) SetPasswordHash(ctx context.Context, userID, hash string) error {
	res := s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", userID).Updates(map[string]any{
		"password_hash":   hash,
		"session_version": gorm.Expr("COALESCE(session_version, 0) + ?", 1),
	})
	return rowsOrNotFound(res)
}

func (s *gormUserStore) List(ctx context.Context) ([]models.User, error) {
	var users []models.User
	if err := s.db.WithContext(ctx).
		Omit("password_hash", "totp_secret", "recovery_code_hashes").
		Order("username").Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}

func (s *gormUserStore) Update(ctx context.Context, u *models.User) error {
	res := s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", u.ID).
		Select("username", "email", "display_name", "roles", "disabled", "session_version").Updates(u)
	return rowsOrNotFound(res)
}

func (s *gormUserStore) SetTwoFactor(ctx context.Context, userID string, secret []byte, enabled bool, recoveryHashes []string) error {
	// Select forces these columns to persist even when zero (disabling clears them);
	// the struct path lets the recovery-code serializer encode the slice.
	res := s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", userID).
		Select("totp_secret", "totp_enabled", "recovery_code_hashes").
		Updates(&models.User{TOTPSecret: secret, TOTPEnabled: enabled, RecoveryCodeHashes: recoveryHashes})
	return rowsOrNotFound(res)
}

func (s *gormUserStore) SetMFARemindedAt(ctx context.Context, userID string, at *time.Time) error {
	res := s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", userID).
		Update("mfa_reminded_at", at)
	return rowsOrNotFound(res)
}

func (s *gormUserStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.User{}, "id = ?", id).Error
}

func (s *gormUserStore) Count(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&models.User{}).Count(&n).Error
	return n, err
}

type gormConnectionStore struct{ db *gorm.DB }

func (s *gormConnectionStore) Create(ctx context.Context, c *models.Connection) error {
	return s.db.WithContext(ctx).Create(c).Error
}

func (s *gormConnectionStore) Get(ctx context.Context, id string) (models.Connection, error) {
	var c models.Connection
	if err := s.db.WithContext(ctx).First(&c, "id = ?", id).Error; err != nil {
		return models.Connection{}, normNotFound(err)
	}
	return c, nil
}

// inChunk bounds IN (...) lists below every supported database's bind limit.
const inChunk = 500

func chunked(ids []string, fn func(part []string) error) error {
	for start := 0; start < len(ids); start += inChunk {
		if err := fn(ids[start:min(start+inChunk, len(ids))]); err != nil {
			return err
		}
	}
	return nil
}

func (s *gormConnectionStore) GetMany(ctx context.Context, ids []string) ([]models.Connection, error) {
	out := make([]models.Connection, 0, len(ids))
	err := chunked(ids, func(part []string) error {
		var list []models.Connection
		if err := s.db.WithContext(ctx).Where("id IN ?", part).Find(&list).Error; err != nil {
			return err
		}
		out = append(out, list...)
		return nil
	})
	return out, err
}

func (s *gormConnectionStore) ListByOwner(ctx context.Context, ownerID string) ([]models.Connection, error) {
	var list []models.Connection
	if err := s.db.WithContext(ctx).Where("owner_id = ?", ownerID).Order("name").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormConnectionStore) List(ctx context.Context) ([]models.Connection, error) {
	var list []models.Connection
	if err := s.db.WithContext(ctx).Order("name").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormConnectionStore) Update(ctx context.Context, c *models.Connection) error {
	res := s.db.WithContext(ctx).Model(&models.Connection{}).Where("id = ?", c.ID).
		Select("name", "protocol", "transport", "shared", "config", "secrets", "recording", "retention_days", "ai_mode", "ai_allow_destructive", "ai_auto_approve", "environment").Updates(c)
	return rowsOrNotFound(res)
}

func (s *gormConnectionStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.Connection{}, "id = ?", id).Error
}

type gormConnectionFolderStore struct{ db *gorm.DB }

func (s *gormConnectionFolderStore) Create(ctx context.Context, f *models.ConnectionFolder) error {
	return s.db.WithContext(ctx).Create(f).Error
}

func (s *gormConnectionFolderStore) Get(ctx context.Context, id string) (models.ConnectionFolder, error) {
	var f models.ConnectionFolder
	if err := s.db.WithContext(ctx).First(&f, "id = ?", id).Error; err != nil {
		return models.ConnectionFolder{}, normNotFound(err)
	}
	return f, nil
}

func (s *gormConnectionFolderStore) ListByUser(ctx context.Context, userID string) ([]models.ConnectionFolder, error) {
	var list []models.ConnectionFolder
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("sort_order, name").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormConnectionFolderStore) Update(ctx context.Context, f *models.ConnectionFolder) error {
	res := s.db.WithContext(ctx).Model(&models.ConnectionFolder{}).Where("id = ?", f.ID).
		Select("parent_id", "name", "color", "sort_order", "updated_at").Updates(f)
	return rowsOrNotFound(res)
}

func (s *gormConnectionFolderStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.ConnectionFolder{}, "id = ?", id).Error
}

type gormConnectionPlacementStore struct{ db *gorm.DB }

func (s *gormConnectionPlacementStore) ListByUser(ctx context.Context, userID string) ([]models.ConnectionPlacement, error) {
	var list []models.ConnectionPlacement
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormConnectionPlacementStore) Set(ctx context.Context, p *models.ConnectionPlacement) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "connection_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"folder_id", "sort_order", "updated_at"}),
	}).Create(p).Error
}

func (s *gormConnectionPlacementStore) SetFavorite(ctx context.Context, userID, connectionID string, favorite bool) error {
	p := models.ConnectionPlacement{
		UserID: userID, ConnectionID: connectionID,
		Favorite: favorite, UpdatedAt: time.Now(),
	}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "connection_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"favorite", "updated_at"}),
	}).Create(&p).Error
}

func (s *gormConnectionPlacementStore) SetHealth(ctx context.Context, userID, connectionID string, h HealthRecord) (bool, error) {
	db := s.db.WithContext(ctx)
	res := db.Model(&models.ConnectionPlacement{}).
		Where("user_id = ? AND connection_id = ? AND (health_reset_at IS NULL OR health_reset_at <= ?)", userID, connectionID, h.SessionStart.UTC()).
		UpdateColumns(map[string]any{"health": h.Health, "health_cause": h.Cause, "health_at": h.At, "health_plugin": h.Plugin})
	if res.Error != nil || res.RowsAffected > 0 {
		return res.Error == nil, res.Error
	}
	// No row matched: either there is none yet, or an edit cleared it after
	// this session opened, which the insert leaves alone.
	p := models.ConnectionPlacement{
		UserID: userID, ConnectionID: connectionID,
		Health: h.Health, HealthCause: h.Cause, HealthAt: &h.At, HealthPlugin: h.Plugin, UpdatedAt: h.At,
	}
	res = db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "connection_id"}},
		DoNothing: true,
	}).Create(&p)
	return res.Error == nil && res.RowsAffected > 0, res.Error
}

func (s *gormConnectionPlacementStore) ClearHealth(ctx context.Context, connectionID string, at time.Time) error {
	return s.db.WithContext(ctx).Model(&models.ConnectionPlacement{}).
		Where("connection_id = ?", connectionID).
		UpdateColumns(map[string]any{"health": "", "health_cause": "", "health_at": nil, "health_plugin": "", "health_reset_at": at.UTC()}).Error
}

func (s *gormConnectionPlacementStore) Delete(ctx context.Context, userID, connectionID string) error {
	return s.db.WithContext(ctx).Delete(&models.ConnectionPlacement{}, "user_id = ? AND connection_id = ?", userID, connectionID).Error
}

func (s *gormConnectionPlacementStore) DeleteByConnection(ctx context.Context, connectionID string) error {
	return s.db.WithContext(ctx).Delete(&models.ConnectionPlacement{}, "connection_id = ?", connectionID).Error
}

func (s *gormConnectionPlacementStore) ClearFolder(ctx context.Context, userID, folderID string) error {
	return s.MoveFolder(ctx, userID, folderID, "")
}

func (s *gormConnectionPlacementStore) MoveFolder(ctx context.Context, userID, folderID, targetFolderID string) error {
	return s.db.WithContext(ctx).Model(&models.ConnectionPlacement{}).
		Where("user_id = ? AND folder_id = ?", userID, folderID).
		Updates(map[string]any{"folder_id": targetFolderID, "updated_at": time.Now()}).Error
}

type gormCredentialStore struct{ db *gorm.DB }

func (s *gormCredentialStore) Create(ctx context.Context, c *models.Credential) error {
	return s.db.WithContext(ctx).Create(c).Error
}

func (s *gormCredentialStore) Get(ctx context.Context, id string) (models.Credential, error) {
	var c models.Credential
	if err := s.db.WithContext(ctx).First(&c, "id = ?", id).Error; err != nil {
		return models.Credential{}, normNotFound(err)
	}
	return c, nil
}

func (s *gormCredentialStore) ListByOwner(ctx context.Context, ownerID string) ([]models.Credential, error) {
	var list []models.Credential
	if err := s.db.WithContext(ctx).Where("owner_id = ?", ownerID).Order("name").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormCredentialStore) Update(ctx context.Context, c *models.Credential) error {
	res := s.db.WithContext(ctx).Model(&models.Credential{}).Where("id = ?", c.ID).
		Select("name", "kind", "username", "protocols", "encrypted_secret").Updates(c)
	return rowsOrNotFound(res)
}

func (s *gormCredentialStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.Credential{}, "id = ?", id).Error
}

type gormGrantStore struct{ db *gorm.DB }

func (s *gormGrantStore) Create(ctx context.Context, g *models.Grant) error {
	return s.db.WithContext(ctx).Create(g).Error
}

func (s *gormGrantStore) DeleteByConnection(ctx context.Context, connectionID string) error {
	return s.db.WithContext(ctx).Delete(&models.Grant{}, "connection_id = ?", connectionID).Error
}

func (s *gormGrantStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.Grant{}, "id = ?", id).Error
}

func (s *gormGrantStore) Get(ctx context.Context, connectionID, subjectID string) (models.Grant, error) {
	var g models.Grant
	if err := s.db.WithContext(ctx).First(&g, "connection_id = ? AND subject_id = ?", connectionID, subjectID).Error; err != nil {
		return models.Grant{}, normNotFound(err)
	}
	return g, nil
}

func (s *gormGrantStore) ListByConnection(ctx context.Context, connectionID string) ([]models.Grant, error) {
	var list []models.Grant
	if err := s.db.WithContext(ctx).Where("connection_id = ?", connectionID).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormGrantStore) ListByConnections(ctx context.Context, connectionIDs []string) ([]models.Grant, error) {
	var out []models.Grant
	err := chunked(connectionIDs, func(part []string) error {
		var list []models.Grant
		if err := s.db.WithContext(ctx).Where("connection_id IN ?", part).Find(&list).Error; err != nil {
			return err
		}
		out = append(out, list...)
		return nil
	})
	return out, err
}

func (s *gormGrantStore) ListBySubject(ctx context.Context, subjectID string) ([]models.Grant, error) {
	var list []models.Grant
	if err := s.db.WithContext(ctx).Where("subject_id = ?", subjectID).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

type gormCredentialGrantStore struct{ db *gorm.DB }

func (s *gormCredentialGrantStore) Create(ctx context.Context, g *models.CredentialGrant) error {
	return s.db.WithContext(ctx).Create(g).Error
}

func (s *gormCredentialGrantStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.CredentialGrant{}, "id = ?", id).Error
}

func (s *gormCredentialGrantStore) Has(ctx context.Context, credentialID, subjectID string) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&models.CredentialGrant{}).
		Where("credential_id = ? AND subject_id = ?", credentialID, subjectID).Count(&n).Error
	return n > 0, err
}

func (s *gormCredentialGrantStore) ListByCredential(ctx context.Context, credentialID string) ([]models.CredentialGrant, error) {
	var list []models.CredentialGrant
	if err := s.db.WithContext(ctx).Where("credential_id = ?", credentialID).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormCredentialGrantStore) ListBySubject(ctx context.Context, subjectID string) ([]models.CredentialGrant, error) {
	var list []models.CredentialGrant
	if err := s.db.WithContext(ctx).Where("subject_id = ?", subjectID).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

type gormAuditStore struct{ db *gorm.DB }

func (s *gormAuditStore) Append(ctx context.Context, e *models.AuditEntry) error {
	return s.db.WithContext(ctx).Create(e).Error
}

func (s *gormAuditStore) List(ctx context.Context, f AuditFilter) ([]models.AuditEntry, error) {
	// id breaks ties in time, so offset pages neither repeat nor skip a row.
	q := s.db.WithContext(ctx).Model(&models.AuditEntry{}).Order("time DESC").Order("id DESC")
	q = applyAuditFilter(q, f)
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	if f.Offset > 0 {
		q = q.Offset(f.Offset)
	}
	var list []models.AuditEntry
	if err := q.Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormAuditStore) Count(ctx context.Context, f AuditFilter) (int64, error) {
	q := s.db.WithContext(ctx).Model(&models.AuditEntry{})
	q = applyAuditFilter(q, f)
	var n int64
	return n, q.Count(&n).Error
}

func applyAuditFilter(q *gorm.DB, f AuditFilter) *gorm.DB {
	if f.UserID != "" {
		q = q.Where("user_id = ?", f.UserID)
	}
	if f.ConnectionID != "" {
		q = q.Where("connection_id = ?", f.ConnectionID)
	}
	if f.Event != "" {
		q = q.Where("LOWER(event) LIKE ?", "%"+strings.ToLower(f.Event)+"%")
	}
	if f.RemoteAddr != "" {
		q = q.Where("LOWER(remote_addr) LIKE ?", "%"+strings.ToLower(f.RemoteAddr)+"%")
	}
	if f.Risk != "" {
		q = q.Where("risk = ?", f.Risk)
	}
	if f.Result != "" {
		q = q.Where("result = ?", f.Result)
	}
	if !f.Since.IsZero() {
		q = q.Where("time >= ?", f.Since)
	}
	if !f.Until.IsZero() {
		q = q.Where("time < ?", f.Until)
	}
	if f.After != nil {
		q = q.Where("(time < ? OR (time = ? AND id < ?))", f.After.Time, f.After.Time, f.After.ID)
	}
	return q
}

func (s *gormAuditStore) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Where("time < ?", before).Delete(&models.AuditEntry{})
	return res.RowsAffected, res.Error
}

type gormPluginStorageStore struct{ db *gorm.DB }

type gormPolicyStore struct{ db *gorm.DB }

func (s *gormPolicyStore) Create(ctx context.Context, p *models.PolicyRule) error {
	return s.db.WithContext(ctx).Create(p).Error
}

func (s *gormPolicyStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.PolicyRule{}, "id = ?", id).Error
}

func (s *gormPolicyStore) List(ctx context.Context) ([]models.PolicyRule, error) {
	var list []models.PolicyRule
	if err := s.db.WithContext(ctx).Order("created_at ASC, id ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormPluginStorageStore) Get(ctx context.Context, f PluginStorageFilter) (models.PluginStorageItem, error) {
	if err := validatePluginStorageFilter(f, pluginStorageFilterRead); err != nil {
		return models.PluginStorageItem{}, err
	}
	if pluginStorageKeyNeedsUniqueConnection(f) {
		var list []models.PluginStorageItem
		if err := applyPluginStorageFilter(s.db.WithContext(ctx), f).Limit(2).Find(&list).Error; err != nil {
			return models.PluginStorageItem{}, err
		}
		switch len(list) {
		case 0:
			return models.PluginStorageItem{}, ErrNotFound
		case 1:
			return list[0], nil
		default:
			return models.PluginStorageItem{}, models.ErrConflict
		}
	}
	var item models.PluginStorageItem
	if err := applyPluginStorageFilter(s.db.WithContext(ctx), f).First(&item).Error; err != nil {
		return models.PluginStorageItem{}, normNotFound(err)
	}
	return item, nil
}

func (s *gormPluginStorageStore) Put(ctx context.Context, item *models.PluginStorageItem) error {
	if err := validatePluginStoragePut(item); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "collection"},
			{Name: "plugin"},
			{Name: "connection_id"},
			{Name: "owner_id"},
			{Name: "item_key"},
		},
		DoUpdates: clause.AssignmentColumns([]string{"value", "content_type", "metadata", "updated_at"}),
	}).Create(item).Error
}

func (s *gormPluginStorageStore) Delete(ctx context.Context, f PluginStorageFilter) error {
	if err := validatePluginStorageFilter(f, pluginStorageFilterListOrDelete); err != nil {
		return err
	}
	if pluginStorageKeyNeedsUniqueConnection(f) {
		var list []models.PluginStorageItem
		if err := applyPluginStorageFilter(s.db.WithContext(ctx), f).Limit(2).Find(&list).Error; err != nil {
			return err
		}
		switch len(list) {
		case 0:
			return ErrNotFound
		case 1:
		default:
			return models.ErrConflict
		}
	}
	res := applyPluginStorageFilter(s.db.WithContext(ctx), f).Delete(&models.PluginStorageItem{})
	return rowsOrNotFound(res)
}

func (s *gormPluginStorageStore) DeleteByConnection(ctx context.Context, connectionID string) error {
	return s.db.WithContext(ctx).Delete(&models.PluginStorageItem{}, "connection_id = ?", connectionID).Error
}

func (s *gormPluginStorageStore) List(ctx context.Context, f PluginStorageFilter) ([]models.PluginStorageItem, error) {
	if err := validatePluginStorageFilter(f, pluginStorageFilterListOrDelete); err != nil {
		return nil, err
	}
	var list []models.PluginStorageItem
	q := applyPluginStorageFilter(s.db.WithContext(ctx), f).
		Order("collection ASC, plugin ASC, connection_id ASC, owner_id ASC, item_key ASC")
	if f.Offset > 0 {
		q = q.Offset(f.Offset)
	}
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	if err := q.Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func applyPluginStorageFilter(q *gorm.DB, f PluginStorageFilter) *gorm.DB {
	if f.Collection != "" {
		q = q.Where("collection = ?", f.Collection)
	}
	if f.Plugin != "" {
		q = q.Where("plugin = ?", f.Plugin)
	}
	if f.ConnectionID != "" {
		q = q.Where("connection_id = ?", f.ConnectionID)
	}
	if f.OwnerID != "" {
		q = q.Where("owner_id = ?", f.OwnerID)
	}
	if f.Key != "" {
		q = q.Where("item_key = ?", f.Key)
	}
	if len(f.Keys) > 0 {
		q = q.Where("item_key IN ?", f.Keys)
	}
	if f.KeyPrefix != "" {
		q = wherePrefix(q, "item_key", f.KeyPrefix)
	}
	if f.ContentType != "" {
		q = q.Where("content_type = ?", f.ContentType)
	}
	if !f.CreatedAfter.IsZero() {
		q = q.Where("created_at >= ?", f.CreatedAfter)
	}
	if !f.CreatedBefore.IsZero() {
		q = q.Where("created_at <= ?", f.CreatedBefore)
	}
	if !f.UpdatedAfter.IsZero() {
		q = q.Where("updated_at >= ?", f.UpdatedAfter)
	}
	if !f.UpdatedBefore.IsZero() {
		q = q.Where("updated_at <= ?", f.UpdatedBefore)
	}
	return q
}

type gormPreferenceStore struct{ db *gorm.DB }

func (s *gormPreferenceStore) Get(ctx context.Context, userID, key string) (models.Preference, error) {
	var p models.Preference
	if err := s.db.WithContext(ctx).First(&p, "user_id = ? AND pref_key = ?", userID, key).Error; err != nil {
		return models.Preference{}, normNotFound(err)
	}
	return p, nil
}

func (s *gormPreferenceStore) List(ctx context.Context, userID, connectionID, prefix string) ([]models.Preference, error) {
	var list []models.Preference
	q := s.db.WithContext(ctx).Where("user_id = ? AND connection_id = ?", userID, connectionID)
	if prefix != "" {
		q = wherePrefix(q, "pref_key", prefix)
	}
	err := q.Order("pref_key").Find(&list).Error
	return list, err
}

// preferenceLocks serialize a user's preference writes in this process. A
// fixed set picked by hashing the user id stays bounded however many users
// write, at the cost of two users now and then sharing one.
var preferenceLocks [64]sync.Mutex

func preferenceLock(userID string) *sync.Mutex {
	h := fnv.New32a()
	_, _ = h.Write([]byte(userID))
	return &preferenceLocks[h.Sum32()%uint32(len(preferenceLocks))]
}

func (s *gormPreferenceStore) Put(ctx context.Context, p *models.Preference, limit int) error {
	// The process lock covers SQLite, which has no row locks; the user row lock
	// covers other instances on a shared database.
	mu := preferenceLock(p.UserID)
	mu.Lock()
	defer mu.Unlock()
	p.UpdatedAt = time.Now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var owner []models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", p.UserID).Find(&owner).Error; err != nil {
			return err
		}
		var exists int64
		if err := tx.Model(&models.Preference{}).Where("user_id = ? AND pref_key = ?", p.UserID, p.Key).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			var n int64
			if err := tx.Model(&models.Preference{}).Where("user_id = ? AND connection_id = ?", p.UserID, p.ConnectionID).Count(&n).Error; err != nil {
				return err
			}
			if n >= int64(limit) {
				return ErrLimitReached
			}
		}
		return tx.Save(p).Error
	})
}

func (s *gormPreferenceStore) Set(ctx context.Context, p *models.Preference) error {
	p.UpdatedAt = time.Now()
	return s.db.WithContext(ctx).Save(p).Error
}

func (s *gormPreferenceStore) Delete(ctx context.Context, userID, key string) error {
	return s.db.WithContext(ctx).Delete(&models.Preference{}, "user_id = ? AND pref_key = ?", userID, key).Error
}

func (s *gormPreferenceStore) DeleteByConnection(ctx context.Context, connectionID string) error {
	return s.db.WithContext(ctx).Delete(&models.Preference{}, "connection_id = ?", connectionID).Error
}

type gormProtocolSettingStore struct{ db *gorm.DB }

func (s *gormProtocolSettingStore) List(ctx context.Context) ([]models.ProtocolSetting, error) {
	var out []models.ProtocolSetting
	if err := s.db.WithContext(ctx).Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (s *gormProtocolSettingStore) Set(ctx context.Context, p *models.ProtocolSetting) error {
	p.UpdatedAt = time.Now()
	return s.db.WithContext(ctx).Save(p).Error
}

type gormInvitationStore struct{ db *gorm.DB }

func (s *gormInvitationStore) Create(ctx context.Context, i *models.Invitation) error {
	return s.db.WithContext(ctx).Create(i).Error
}

func (s *gormInvitationStore) Get(ctx context.Context, id string) (models.Invitation, error) {
	var i models.Invitation
	if err := s.db.WithContext(ctx).First(&i, "id = ?", id).Error; err != nil {
		return models.Invitation{}, normNotFound(err)
	}
	return i, nil
}

func (s *gormInvitationStore) GetByTokenHash(ctx context.Context, tokenHash string) (models.Invitation, error) {
	var i models.Invitation
	if err := s.db.WithContext(ctx).First(&i, "token_hash = ?", tokenHash).Error; err != nil {
		return models.Invitation{}, normNotFound(err)
	}
	return i, nil
}

func (s *gormInvitationStore) List(ctx context.Context) ([]models.Invitation, error) {
	var list []models.Invitation
	if err := s.db.WithContext(ctx).Order("created_at DESC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormInvitationStore) Update(ctx context.Context, i *models.Invitation) error {
	res := s.db.WithContext(ctx).Model(&models.Invitation{}).Where("id = ?", i.ID).
		Select("status", "accepted_at").Updates(i)
	return rowsOrNotFound(res)
}

func (s *gormInvitationStore) Consume(ctx context.Context, id string, acceptedAt time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&models.Invitation{}).
		Where("id = ? AND status = ? AND expires_at > ?", id, string(models.InvitePending), acceptedAt).
		Updates(map[string]any{"status": string(models.InviteAccepted), "accepted_at": acceptedAt})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *gormInvitationStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.Invitation{}, "id = ?", id).Error
}

type gormRecordingStore struct{ db *gorm.DB }

func (s *gormRecordingStore) Create(ctx context.Context, r *models.Recording) error {
	return s.db.WithContext(ctx).Create(r).Error
}

func (s *gormRecordingStore) Get(ctx context.Context, id string) (models.Recording, error) {
	var r models.Recording
	if err := s.db.WithContext(ctx).First(&r, "id = ?", id).Error; err != nil {
		return models.Recording{}, normNotFound(err)
	}
	return r, nil
}

func (s *gormRecordingStore) Update(ctx context.Context, r *models.Recording) error {
	// A map (not a struct) guarantees every column is written — including the
	// nullable *time.Time fields back to NULL — matching the memory store.
	res := s.db.WithContext(ctx).Model(&models.Recording{}).Where("id = ?", r.ID).
		Updates(map[string]any{
			"status":      r.Status,
			"title":       r.Title,
			"ended_at":    r.EndedAt,
			"duration_ms": r.DurationMS,
			"size":        r.Size,
			"checksum":    r.Checksum,
			"storage_key": r.StorageKey,
			"error":       r.Error,
			"expires_at":  r.ExpiresAt,
			"truncated":   r.Truncated,
		})
	return rowsOrNotFound(res)
}

func (s *gormRecordingStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.Recording{}, "id = ?", id).Error
}

func (s *gormRecordingStore) List(ctx context.Context, f RecordingFilter) ([]models.Recording, error) {
	q := s.db.WithContext(ctx).Model(&models.Recording{}).Order("started_at DESC")
	if f.UserID != "" {
		q = q.Where("user_id = ?", f.UserID)
	}
	if f.ConnectionID != "" {
		q = q.Where("connection_id = ?", f.ConnectionID)
	}
	if f.Protocol != "" {
		q = q.Where("protocol = ?", f.Protocol)
	}
	if f.Class != "" {
		q = q.Where("class = ?", f.Class)
	}
	if f.Format != "" {
		q = q.Where("format = ?", f.Format)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if !f.Since.IsZero() {
		q = q.Where("started_at >= ?", f.Since)
	}
	if !f.Until.IsZero() {
		q = q.Where("started_at <= ?", f.Until)
	}
	if !f.ExpiredBefore.IsZero() {
		q = q.Where("expires_at IS NOT NULL AND expires_at <= ?", f.ExpiredBefore)
	}
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	var list []models.Recording
	if err := q.Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

type gormAIProviderStore struct{ db *gorm.DB }

func (s *gormAIProviderStore) Create(ctx context.Context, c *models.AIProviderConfig) error {
	return s.db.WithContext(ctx).Create(c).Error
}

func (s *gormAIProviderStore) Get(ctx context.Context, id string) (models.AIProviderConfig, error) {
	var c models.AIProviderConfig
	if err := s.db.WithContext(ctx).First(&c, "id = ?", id).Error; err != nil {
		return models.AIProviderConfig{}, normNotFound(err)
	}
	return c, nil
}

func (s *gormAIProviderStore) ListByOwner(ctx context.Context, ownerID string) ([]models.AIProviderConfig, error) {
	var list []models.AIProviderConfig
	if err := s.db.WithContext(ctx).Where("owner_id = ?", ownerID).Order("created_at").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormAIProviderStore) Update(ctx context.Context, c *models.AIProviderConfig) error {
	// Struct update, not a map: map assignments bypass the `models` field's JSON
	// serializer and bind the slice as a SQL value tuple.
	res := s.db.WithContext(ctx).Model(&models.AIProviderConfig{}).Where("id = ?", c.ID).
		Select("kind", "name", "base_url", "model", "api_key_ciphertext", "updated_at").Updates(c)
	return rowsOrNotFound(res)
}

func (s *gormAIProviderStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.AIProviderConfig{}, "id = ?", id).Error
}

type gormAIConversationStore struct{ db *gorm.DB }

func (s *gormAIConversationStore) Create(ctx context.Context, c *models.AIConversation) error {
	return s.db.WithContext(ctx).Create(c).Error
}

func (s *gormAIConversationStore) Get(ctx context.Context, id string) (models.AIConversation, error) {
	var c models.AIConversation
	if err := s.db.WithContext(ctx).First(&c, "id = ?", id).Error; err != nil {
		return models.AIConversation{}, normNotFound(err)
	}
	return c, nil
}

func (s *gormAIConversationStore) List(ctx context.Context, ownerID, connectionID string) ([]models.AIConversation, error) {
	var list []models.AIConversation
	q := s.db.WithContext(ctx).Where("owner_id = ?", ownerID)
	if connectionID != "" {
		q = q.Where("connection_id = ?", connectionID)
	}
	if err := q.Order("updated_at DESC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormAIConversationStore) Update(ctx context.Context, c *models.AIConversation) error {
	res := s.db.WithContext(ctx).Model(&models.AIConversation{}).Where("id = ?", c.ID).
		Updates(map[string]any{
			"title":          c.Title,
			"title_resolved": c.TitleResolved,
			"provider_id":    c.ProviderID,
			"model":          c.Model,
			"summary":        c.Summary,
			"updated_at":     c.UpdatedAt,
		})
	return rowsOrNotFound(res)
}

func (s *gormAIConversationStore) DeleteByConnection(ctx context.Context, connectionID string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		threads := tx.Model(&models.AIConversation{}).Select("id").Where("connection_id = ?", connectionID)
		if err := tx.Where("conversation_id IN (?)", threads).Delete(&models.AIMessage{}).Error; err != nil {
			return err
		}
		return tx.Where("connection_id = ?", connectionID).Delete(&models.AIConversation{}).Error
	})
}

func (s *gormAIConversationStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&models.AIConversation{}, "id = ?", id).Error
}

type gormAIMessageStore struct{ db *gorm.DB }

var aiMessageSeqLocks sync.Map

func (s *gormAIMessageStore) Append(ctx context.Context, m *models.AIMessage) error {
	var unlock func()
	if m.Seq < 0 {
		unlock = lockAIMessageSeq(m.ConversationID)
		defer unlock()
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if m.Seq < 0 {
			var maxSeq int
			if err := tx.Model(&models.AIMessage{}).
				Where("conversation_id = ?", m.ConversationID).
				Select("COALESCE(MAX(seq), -1)").
				Row().
				Scan(&maxSeq); err != nil {
				return err
			}
			m.Seq = maxSeq + 1
		}
		return tx.Create(m).Error
	})
}

func lockAIMessageSeq(conversationID string) func() {
	raw, _ := aiMessageSeqLocks.LoadOrStore(conversationID, &sync.Mutex{})
	mu := raw.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (s *gormAIMessageStore) List(ctx context.Context, conversationID string) ([]models.AIMessage, error) {
	var list []models.AIMessage
	if err := s.db.WithContext(ctx).Where("conversation_id = ?", conversationID).Order("seq, created_at").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormAIMessageStore) Recent(ctx context.Context, conversationID string, limit int) ([]models.AIMessage, error) {
	var list []models.AIMessage
	if err := s.db.WithContext(ctx).Where("conversation_id = ?", conversationID).
		Order("seq DESC, created_at DESC").Limit(limit).Find(&list).Error; err != nil {
		return nil, err
	}
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	return list, nil
}

func (s *gormAIMessageStore) Range(ctx context.Context, conversationID string, offset, limit int) ([]models.AIMessage, error) {
	var list []models.AIMessage
	if err := s.db.WithContext(ctx).Where("conversation_id = ?", conversationID).
		Order("seq, created_at").Offset(offset).Limit(limit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormAIMessageStore) Count(ctx context.Context, conversationID string) (int, error) {
	var n int64
	if err := s.db.WithContext(ctx).Model(&models.AIMessage{}).Where("conversation_id = ?", conversationID).Count(&n).Error; err != nil {
		return 0, err
	}
	return int(n), nil
}

func (s *gormAIMessageStore) LastWithRole(ctx context.Context, conversationID, role string) (models.AIMessage, error) {
	var m models.AIMessage
	err := s.db.WithContext(ctx).Where("conversation_id = ? AND role = ?", conversationID, role).
		Order("seq DESC, created_at DESC").Limit(1).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.AIMessage{}, ErrNotFound
	}
	return m, err
}

func (s *gormAIMessageStore) DeleteFrom(ctx context.Context, conversationID string, seq int) error {
	unlock := lockAIMessageSeq(conversationID)
	defer unlock()
	return s.db.WithContext(ctx).Delete(&models.AIMessage{}, "conversation_id = ? AND seq >= ?", conversationID, seq).Error
}

func (s *gormAIMessageStore) DeleteByConversation(ctx context.Context, conversationID string) error {
	return s.db.WithContext(ctx).Delete(&models.AIMessage{}, "conversation_id = ?", conversationID).Error
}

type gormLiveStateLeaseStore struct{ db *gorm.DB }

func (s *gormLiveStateLeaseStore) Claim(ctx context.Context, lease *models.LiveStateLease, replace bool, now time.Time) (models.LiveStateLease, error) {
	var out models.LiveStateLease
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cur models.LiveStateLease
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&cur, "lease_key = ?", lease.Key).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			out = *lease
			out.CreatedAt = now
			out.UpdatedAt = now
			return tx.Create(&out).Error
		case err != nil:
			return err
		}

		if now.Before(cur.ExpiresAt) && !replace {
			out = cur
			return models.ErrConflict
		}
		cur.InstanceID = lease.InstanceID
		cur.InternalURL = preferredInternalURLForClaim(cur, *lease)
		cur.InternalURLs = lease.InternalURLs
		cur.LeaseID = lease.LeaseID
		cur.ExpiresAt = lease.ExpiresAt
		cur.UpdatedAt = now
		out = cur
		return tx.Save(&cur).Error
	})
	return out, err
}

func (s *gormLiveStateLeaseStore) Get(ctx context.Context, key string, now time.Time) (models.LiveStateLease, error) {
	var lease models.LiveStateLease
	if err := s.db.WithContext(ctx).First(&lease, "lease_key = ?", key).Error; err != nil {
		return models.LiveStateLease{}, normNotFound(err)
	}
	if !now.Before(lease.ExpiresAt) {
		_ = s.db.WithContext(ctx).Delete(&models.LiveStateLease{}, "lease_key = ?", key).Error
		return models.LiveStateLease{}, ErrNotFound
	}
	return lease, nil
}

func (s *gormLiveStateLeaseStore) Renew(ctx context.Context, key, leaseID string, expiresAt, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&models.LiveStateLease{}).
		Where("lease_key = ? AND lease_id = ? AND expires_at > ?", key, leaseID, now).
		Updates(map[string]any{"expires_at": expiresAt, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *gormLiveStateLeaseStore) PreferInternalURL(ctx context.Context, key, leaseID, internalURL string, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&models.LiveStateLease{}).
		Where("lease_key = ? AND lease_id = ? AND expires_at > ?", key, leaseID, now).
		Updates(map[string]any{"internal_url": internalURL, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *gormLiveStateLeaseStore) Release(ctx context.Context, key, leaseID string) error {
	return s.db.WithContext(ctx).Delete(&models.LiveStateLease{}, "lease_key = ? AND lease_id = ?", key, leaseID).Error
}

func (s *gormLiveStateLeaseStore) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Delete(&models.LiveStateLease{}, "expires_at <= ?", now)
	return res.RowsAffected, res.Error
}

type gormEnrollmentStore struct{ db *gorm.DB }

func (s *gormEnrollmentStore) Create(ctx context.Context, e *models.AgentEnrollment) error {
	return s.db.WithContext(ctx).Create(e).Error
}

func (s *gormEnrollmentStore) Get(ctx context.Context, id string) (models.AgentEnrollment, error) {
	var e models.AgentEnrollment
	if err := s.db.WithContext(ctx).First(&e, "id = ?", id).Error; err != nil {
		return models.AgentEnrollment{}, normNotFound(err)
	}
	return e, nil
}

func (s *gormEnrollmentStore) GetByTokenHash(ctx context.Context, tokenHash string) (models.AgentEnrollment, error) {
	var e models.AgentEnrollment
	if err := s.db.WithContext(ctx).First(&e, "token_hash = ?", tokenHash).Error; err != nil {
		return models.AgentEnrollment{}, normNotFound(err)
	}
	return e, nil
}

func (s *gormEnrollmentStore) ListByConnection(ctx context.Context, connectionID string) ([]models.AgentEnrollment, error) {
	var list []models.AgentEnrollment
	if err := s.db.WithContext(ctx).Where("connection_id = ?", connectionID).Order("created_at DESC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *gormEnrollmentStore) UpdateStatus(ctx context.Context, id string, status models.AgentEnrollmentStatus) error {
	res := s.db.WithContext(ctx).Model(&models.AgentEnrollment{}).Where("id = ?", id).
		Update("status", string(status))
	return rowsOrNotFound(res)
}

func (s *gormEnrollmentStore) UpdateToken(ctx context.Context, id, tokenHash string, expiresAt time.Time) error {
	res := s.db.WithContext(ctx).Model(&models.AgentEnrollment{}).Where("id = ?", id).
		Updates(map[string]any{"token_hash": tokenHash, "expires_at": expiresAt, "updated_at": time.Now()})
	return rowsOrNotFound(res)
}

func (s *gormEnrollmentStore) Consume(ctx context.Context, id string, now time.Time, agentVersion string) (bool, error) {
	res := s.db.WithContext(ctx).Model(&models.AgentEnrollment{}).
		Where(
			"id = ? AND (status IN ? OR (status = ? AND expires_at > ?))",
			id,
			[]string{string(models.EnrollmentOffline), string(models.EnrollmentOnline)},
			string(models.EnrollmentPending),
			now,
		).
		Updates(map[string]any{"status": string(models.EnrollmentOnline), "agent_version": agentVersion, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}
