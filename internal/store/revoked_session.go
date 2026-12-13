package store

import (
	"context"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/charlesng35/shellcn/internal/models"
)

type gormRevokedSessionStore struct{ db *gorm.DB }

func (s *gormRevokedSessionStore) Revoke(ctx context.Context, digest string, expiresAt time.Time) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "digest"}},
		DoUpdates: clause.AssignmentColumns([]string{"expires_at"}),
	}).Create(&models.RevokedSession{Digest: digest, ExpiresAt: expiresAt}).Error
}

func (s *gormRevokedSessionStore) Revoked(ctx context.Context, digest string, now time.Time) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&models.RevokedSession{}).
		Where("digest = ? AND expires_at > ?", digest, now).Limit(1).Count(&n).Error
	return n > 0, err
}

func (s *gormRevokedSessionStore) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Where("expires_at <= ?", now).Delete(&models.RevokedSession{})
	return res.RowsAffected, res.Error
}

type memRevokedSessionStore struct {
	mu sync.Mutex
	m  map[string]time.Time
}

func (s *memRevokedSessionStore) Revoke(_ context.Context, digest string, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[digest] = expiresAt
	return nil
}

func (s *memRevokedSessionStore) Revoked(_ context.Context, digest string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.m[digest]
	return ok && exp.After(now), nil
}

func (s *memRevokedSessionStore) DeleteExpired(_ context.Context, now time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for d, exp := range s.m {
		if !exp.After(now) {
			delete(s.m, d)
			n++
		}
	}
	return n, nil
}
