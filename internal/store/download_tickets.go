package store

import (
	"context"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/charlesng35/shellcn/internal/models"
)

// DownloadTicketStore keeps captured download invocations until they are
// redeemed once or expire. Take is single-use across instances: of two
// concurrent takes of one ticket, only one gets it.
type DownloadTicketStore interface {
	Create(ctx context.Context, t *models.DownloadTicket, now time.Time) error
	Take(ctx context.Context, ticketHash string, now time.Time) (models.DownloadTicket, error)
	DeleteByConnection(ctx context.Context, connectionID string) error
	// CountOpen counts a user's tickets that are neither taken nor expired.
	CountOpen(ctx context.Context, userID string, now time.Time) (int64, error)
	// DeleteExpired drops expired tickets, bodies included.
	DeleteExpired(ctx context.Context, now time.Time) error
}

type gormDownloadTicketStore struct{ db *gorm.DB }

// Create also drops expired tickets, which keeps the table at the handful
// minted in the last TTL without a separate janitor.
func (s *gormDownloadTicketStore) Create(ctx context.Context, t *models.DownloadTicket, now time.Time) error {
	db := s.db.WithContext(ctx)
	if err := db.Where("expires_at <= ?", now).Delete(&models.DownloadTicket{}).Error; err != nil {
		return err
	}
	t.CreatedAt = now
	return db.Create(t).Error
}

func (s *gormDownloadTicketStore) Take(ctx context.Context, ticketHash string, now time.Time) (models.DownloadTicket, error) {
	var t models.DownloadTicket
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&t, "ticket_hash = ?", ticketHash).Error; err != nil {
			return normNotFound(err)
		}
		res := tx.Delete(&models.DownloadTicket{}, "ticket_hash = ?", ticketHash)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return models.DownloadTicket{}, err
	}
	if !now.Before(t.ExpiresAt) {
		return models.DownloadTicket{}, ErrNotFound
	}
	return t, nil
}

func (s *gormDownloadTicketStore) DeleteByConnection(ctx context.Context, connectionID string) error {
	return s.db.WithContext(ctx).Where("connection_id = ?", connectionID).Delete(&models.DownloadTicket{}).Error
}

func (s *gormDownloadTicketStore) CountOpen(ctx context.Context, userID string, now time.Time) (int64, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&models.DownloadTicket{}).Where("user_id = ? AND expires_at > ?", userID, now).Count(&n).Error
	return n, err
}

func (s *gormDownloadTicketStore) DeleteExpired(ctx context.Context, now time.Time) error {
	return s.db.WithContext(ctx).Where("expires_at <= ?", now).Delete(&models.DownloadTicket{}).Error
}

type memDownloadTicketStore struct {
	mu sync.Mutex
	m  map[string]models.DownloadTicket
}

func (s *memDownloadTicketStore) Create(_ context.Context, t *models.DownloadTicket, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.m {
		if !now.Before(v.ExpiresAt) {
			delete(s.m, k)
		}
	}
	t.CreatedAt = now
	s.m[t.TicketHash] = *t
	return nil
}

func (s *memDownloadTicketStore) Take(_ context.Context, ticketHash string, now time.Time) (models.DownloadTicket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.m[ticketHash]
	delete(s.m, ticketHash)
	if !ok || !now.Before(t.ExpiresAt) {
		return models.DownloadTicket{}, ErrNotFound
	}
	return t, nil
}

func (s *memDownloadTicketStore) DeleteByConnection(_ context.Context, connectionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.m {
		if v.ConnectionID == connectionID {
			delete(s.m, k)
		}
	}
	return nil
}

func (s *memDownloadTicketStore) CountOpen(_ context.Context, userID string, now time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for _, t := range s.m {
		if t.UserID == userID && now.Before(t.ExpiresAt) {
			n++
		}
	}
	return n, nil
}

func (s *memDownloadTicketStore) DeleteExpired(_ context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.m {
		if !now.Before(v.ExpiresAt) {
			delete(s.m, k)
		}
	}
	return nil
}
