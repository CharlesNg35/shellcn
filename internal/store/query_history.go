package store

import (
	"context"
	"sort"
	"strings"
	"sync"

	"gorm.io/gorm"

	"github.com/charlesng35/shellcn/internal/models"
)

type gormQueryHistoryStore struct{ db *gorm.DB }

func (s *gormQueryHistoryStore) Create(ctx context.Context, e *models.QueryHistoryEntry) error {
	return s.db.WithContext(ctx).Create(e).Error
}

func (s *gormQueryHistoryStore) List(ctx context.Context, ownerID, connectionID string) ([]models.QueryHistoryEntry, error) {
	var list []models.QueryHistoryEntry
	err := s.db.WithContext(ctx).
		Where("owner_id = ? AND connection_id = ?", ownerID, connectionID).
		Order("created_at DESC").Order("id DESC").Find(&list).Error
	return list, err
}

func (s *gormQueryHistoryStore) Touch(ctx context.Context, e *models.QueryHistoryEntry) error {
	res := s.db.WithContext(ctx).Model(&models.QueryHistoryEntry{}).
		Where("id = ? AND owner_id = ?", e.ID, e.OwnerID).
		Select("status", "elapsed_ms", "row_count", "statements", "created_at").
		Updates(e)
	return rowsOrNotFound(res)
}

func (s *gormQueryHistoryStore) Delete(ctx context.Context, ownerID, id string) error {
	return rowsOrNotFound(s.db.WithContext(ctx).
		Where("id = ? AND owner_id = ?", id, ownerID).
		Delete(&models.QueryHistoryEntry{}))
}

func (s *gormQueryHistoryStore) DeleteAll(ctx context.Context, ownerID, connectionID string) error {
	return s.db.WithContext(ctx).
		Where("owner_id = ? AND connection_id = ?", ownerID, connectionID).
		Delete(&models.QueryHistoryEntry{}).Error
}

func (s *gormQueryHistoryStore) Prune(ctx context.Context, ownerID, connectionID string, keep int) error {
	var stale []string
	err := s.db.WithContext(ctx).Model(&models.QueryHistoryEntry{}).
		Where("owner_id = ? AND connection_id = ?", ownerID, connectionID).
		Order("created_at DESC").Order("id DESC").
		Offset(keep).Limit(10_000).Pluck("id", &stale).Error
	if err != nil || len(stale) == 0 {
		return err
	}
	return s.db.WithContext(ctx).Where("id IN ?", stale).Delete(&models.QueryHistoryEntry{}).Error
}

type gormSavedQueryStore struct{ db *gorm.DB }

func (s *gormSavedQueryStore) Create(ctx context.Context, q *models.SavedQuery) error {
	return s.db.WithContext(ctx).Create(q).Error
}

func (s *gormSavedQueryStore) Get(ctx context.Context, ownerID, id string) (models.SavedQuery, error) {
	var q models.SavedQuery
	if err := s.db.WithContext(ctx).First(&q, "id = ? AND owner_id = ?", id, ownerID).Error; err != nil {
		return models.SavedQuery{}, normNotFound(err)
	}
	return q, nil
}

func (s *gormSavedQueryStore) List(ctx context.Context, ownerID, connectionID string) ([]models.SavedQuery, error) {
	var list []models.SavedQuery
	err := s.db.WithContext(ctx).
		Where("owner_id = ? AND connection_id = ?", ownerID, connectionID).
		Order("name").Order("id").Find(&list).Error
	return list, err
}

func (s *gormSavedQueryStore) Update(ctx context.Context, q *models.SavedQuery) error {
	res := s.db.WithContext(ctx).Model(&models.SavedQuery{}).
		Where("id = ? AND owner_id = ?", q.ID, q.OwnerID).
		Select("name", "scope", "query_ciphertext", "updated_at").
		Updates(q)
	return rowsOrNotFound(res)
}

func (s *gormSavedQueryStore) Delete(ctx context.Context, ownerID, id string) error {
	return rowsOrNotFound(s.db.WithContext(ctx).
		Where("id = ? AND owner_id = ?", id, ownerID).
		Delete(&models.SavedQuery{}))
}

type memQueryHistoryStore struct {
	mu sync.Mutex
	m  map[string]models.QueryHistoryEntry
}

func (s *memQueryHistoryStore) Create(_ context.Context, e *models.QueryHistoryEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[e.ID]; ok {
		return models.ErrConflict
	}
	s.m[e.ID] = *e
	return nil
}

func (s *memQueryHistoryStore) list(ownerID, connectionID string) []models.QueryHistoryEntry {
	var list []models.QueryHistoryEntry
	for _, e := range s.m {
		if e.OwnerID == ownerID && e.ConnectionID == connectionID {
			list = append(list, e)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.After(list[j].CreatedAt)
		}
		return list[i].ID > list[j].ID
	})
	return list
}

func (s *memQueryHistoryStore) List(_ context.Context, ownerID, connectionID string) ([]models.QueryHistoryEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list(ownerID, connectionID), nil
}

func (s *memQueryHistoryStore) Touch(_ context.Context, e *models.QueryHistoryEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.m[e.ID]
	if !ok || cur.OwnerID != e.OwnerID {
		return ErrNotFound
	}
	cur.Status, cur.ElapsedMS, cur.RowCount, cur.Statements, cur.CreatedAt = e.Status, e.ElapsedMS, e.RowCount, e.Statements, e.CreatedAt
	s.m[e.ID] = cur
	return nil
}

func (s *memQueryHistoryStore) Delete(_ context.Context, ownerID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.m[id]
	if !ok || cur.OwnerID != ownerID {
		return ErrNotFound
	}
	delete(s.m, id)
	return nil
}

func (s *memQueryHistoryStore) DeleteAll(_ context.Context, ownerID, connectionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, e := range s.m {
		if e.OwnerID == ownerID && e.ConnectionID == connectionID {
			delete(s.m, id)
		}
	}
	return nil
}

func (s *memQueryHistoryStore) Prune(_ context.Context, ownerID, connectionID string, keep int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.list(ownerID, connectionID)
	for i := keep; i < len(list); i++ {
		delete(s.m, list[i].ID)
	}
	return nil
}

type memSavedQueryStore struct {
	mu sync.Mutex
	m  map[string]models.SavedQuery
}

func (s *memSavedQueryStore) Create(_ context.Context, q *models.SavedQuery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[q.ID]; ok {
		return models.ErrConflict
	}
	s.m[q.ID] = *q
	return nil
}

func (s *memSavedQueryStore) Get(_ context.Context, ownerID, id string) (models.SavedQuery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q, ok := s.m[id]
	if !ok || q.OwnerID != ownerID {
		return models.SavedQuery{}, ErrNotFound
	}
	return q, nil
}

func (s *memSavedQueryStore) List(_ context.Context, ownerID, connectionID string) ([]models.SavedQuery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []models.SavedQuery
	for _, q := range s.m {
		if q.OwnerID == ownerID && q.ConnectionID == connectionID {
			list = append(list, q)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if c := strings.Compare(list[i].Name, list[j].Name); c != 0 {
			return c < 0
		}
		return list[i].ID < list[j].ID
	})
	return list, nil
}

func (s *memSavedQueryStore) Update(_ context.Context, q *models.SavedQuery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.m[q.ID]
	if !ok || cur.OwnerID != q.OwnerID {
		return ErrNotFound
	}
	cur.Name, cur.Scope, cur.QueryCiphertext, cur.UpdatedAt = q.Name, q.Scope, q.QueryCiphertext, q.UpdatedAt
	s.m[q.ID] = cur
	return nil
}

func (s *memSavedQueryStore) Delete(_ context.Context, ownerID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.m[id]
	if !ok || cur.OwnerID != ownerID {
		return ErrNotFound
	}
	delete(s.m, id)
	return nil
}
