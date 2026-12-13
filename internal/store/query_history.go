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

func (s *gormQueryHistoryStore) Get(ctx context.Context, ownerID, id string) (models.QueryHistoryEntry, error) {
	var e models.QueryHistoryEntry
	if err := s.db.WithContext(ctx).First(&e, "id = ? AND owner_id = ?", id, ownerID).Error; err != nil {
		return models.QueryHistoryEntry{}, normNotFound(err)
	}
	return e, nil
}

func (s *gormQueryHistoryStore) Page(ctx context.Context, ownerID, connectionID string, q HistoryQuery) ([]models.QueryHistoryEntry, error) {
	tx := s.db.WithContext(ctx).Where("owner_id = ? AND connection_id = ?", ownerID, connectionID)
	if q.Scope != "" {
		tx = tx.Where("scope = ?", q.Scope)
	}
	if q.Before != "" {
		var last models.QueryHistoryEntry
		err := s.db.WithContext(ctx).Select("id", "created_at").
			First(&last, "id = ? AND owner_id = ? AND connection_id = ?", q.Before, ownerID, connectionID).Error
		if err != nil {
			return nil, normNotFound(err)
		}
		tx = tx.Where("created_at < ? OR (created_at = ? AND id < ?)", last.CreatedAt, last.CreatedAt, last.ID)
	}
	if q.Limit > 0 {
		tx = tx.Limit(q.Limit)
	}
	var list []models.QueryHistoryEntry
	err := tx.Order("created_at DESC").Order("id DESC").Find(&list).Error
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

func (s *gormQueryHistoryStore) DeleteByConnection(ctx context.Context, connectionID string) error {
	return s.db.WithContext(ctx).Where("connection_id = ?", connectionID).Delete(&models.QueryHistoryEntry{}).Error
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

func (s *gormSavedQueryStore) DeleteByConnection(ctx context.Context, connectionID string) error {
	return s.db.WithContext(ctx).Where("connection_id = ?", connectionID).Delete(&models.SavedQuery{}).Error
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

func (s *memQueryHistoryStore) Get(_ context.Context, ownerID, id string) (models.QueryHistoryEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[id]
	if !ok || e.OwnerID != ownerID {
		return models.QueryHistoryEntry{}, ErrNotFound
	}
	return e, nil
}

func (s *memQueryHistoryStore) Page(_ context.Context, ownerID, connectionID string, q HistoryQuery) ([]models.QueryHistoryEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if q.Before != "" {
		if last, ok := s.m[q.Before]; !ok || last.OwnerID != ownerID || last.ConnectionID != connectionID {
			return nil, ErrNotFound
		}
	}
	out := []models.QueryHistoryEntry{}
	skipping := q.Before != ""
	for _, e := range s.list(ownerID, connectionID) {
		if skipping {
			skipping = e.ID != q.Before
			continue
		}
		if q.Scope != "" && e.Scope != q.Scope {
			continue
		}
		if q.Limit > 0 && len(out) == q.Limit {
			break
		}
		out = append(out, e)
	}
	return out, nil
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

func (s *memQueryHistoryStore) DeleteByConnection(_ context.Context, connectionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, e := range s.m {
		if e.ConnectionID == connectionID {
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

func (s *memSavedQueryStore) DeleteByConnection(_ context.Context, connectionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, q := range s.m {
		if q.ConnectionID == connectionID {
			delete(s.m, id)
		}
	}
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
