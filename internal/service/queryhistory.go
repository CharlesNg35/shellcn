package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/secrets"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	MaxQueryBytes          = 256 << 10
	MaxQueryHistoryEntries = 500
	MaxSavedQueries        = 500
	MaxQueryScopeLen       = 200
	MaxSavedQueryNameLen   = 120
	DefaultHistoryPage     = 50
	MaxHistoryPage         = 200
	historySearchBatch     = 50
)

// QueryHistoryService keeps each user's query-editor history and saved
// queries per connection. Query text can carry secrets (passwords in
// CREATE USER, tokens in filters), so it is encrypted before it reaches the
// store and is never logged; search runs over the decrypted text in memory,
// which the per-connection caps keep cheap.
type QueryHistoryService struct {
	history store.QueryHistoryStore
	saved   store.SavedQueryStore
	vault   secrets.SecretStore
	now     func() time.Time
}

func NewQueryHistoryService(history store.QueryHistoryStore, saved store.SavedQueryStore, vault secrets.SecretStore) *QueryHistoryService {
	return &QueryHistoryService{history: history, saved: saved, vault: vault, now: func() time.Time { return time.Now().UTC() }}
}

// RecordInput is one finished run of a query editor.
type RecordInput struct {
	Scope      string             `json:"scope"`
	Query      string             `json:"query"`
	Status     models.QueryStatus `json:"status"`
	ElapsedMS  int64              `json:"elapsedMs"`
	RowCount   int64              `json:"rowCount"`
	Statements int                `json:"statements"`
}

// HistoryFilter selects history entries; an empty Scope means every scope.
type HistoryFilter struct {
	Scope  string
	Search string
	Limit  int
	// Before is the id of the last entry of the previous page.
	Before string
}

// HistoryPage is a page of history, newest first.
type HistoryPage struct {
	Items   []models.QueryHistoryItem `json:"items"`
	HasMore bool                      `json:"hasMore"`
}

// SavedQueryInput creates or updates a saved query.
type SavedQueryInput struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
	Query string `json:"query"`
}

func validQuery(query string) (string, error) {
	if strings.TrimSpace(query) == "" {
		return "", fmt.Errorf("%w: query is required", plugin.ErrInvalidInput)
	}
	if len(query) > MaxQueryBytes {
		return "", fmt.Errorf("%w: query is larger than %d KiB", plugin.ErrTooLarge, MaxQueryBytes>>10)
	}
	if !utf8.ValidString(query) {
		return "", fmt.Errorf("%w: query is not valid UTF-8", plugin.ErrInvalidInput)
	}
	return query, nil
}

func validScope(scope string) (string, error) {
	scope = strings.TrimSpace(scope)
	if len(scope) > MaxQueryScopeLen {
		return "", fmt.Errorf("%w: scope is longer than %d characters", plugin.ErrInvalidInput, MaxQueryScopeLen)
	}
	return scope, nil
}

func validStatus(status models.QueryStatus) (models.QueryStatus, error) {
	switch status {
	case "":
		return models.QueryStatusOK, nil
	case models.QueryStatusOK, models.QueryStatusError, models.QueryStatusCancelled:
		return status, nil
	default:
		return "", fmt.Errorf("%w: unknown status %q", plugin.ErrInvalidInput, status)
	}
}

func (s *QueryHistoryService) encrypt(ctx context.Context, query string) ([]byte, error) {
	return s.vault.Encrypt(ctx, []byte(query))
}

func (s *QueryHistoryService) decrypt(ctx context.Context, ciphertext []byte) (string, error) {
	plain, err := s.vault.Decrypt(ctx, ciphertext)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// Record adds a run to the user's history. Running the same text again in the
// same scope moves the newest entry up instead of adding a duplicate.
func (s *QueryHistoryService) Record(ctx context.Context, ownerID, connectionID string, in RecordInput) (models.QueryHistoryItem, error) {
	query, err := validQuery(in.Query)
	if err != nil {
		return models.QueryHistoryItem{}, err
	}
	scope, err := validScope(in.Scope)
	if err != nil {
		return models.QueryHistoryItem{}, err
	}
	status, err := validStatus(in.Status)
	if err != nil {
		return models.QueryHistoryItem{}, err
	}
	entry := models.QueryHistoryEntry{
		OwnerID: ownerID, ConnectionID: connectionID, Scope: scope, Status: status,
		ElapsedMS: max(in.ElapsedMS, 0), RowCount: max(in.RowCount, 0), Statements: max(in.Statements, 0),
		CreatedAt: s.now(),
	}
	latest, err := s.history.Page(ctx, ownerID, connectionID, store.HistoryQuery{Scope: scope, Limit: 1})
	if err != nil {
		return models.QueryHistoryItem{}, err
	}
	if len(latest) == 1 {
		latest := latest[0]
		if text, err := s.decrypt(ctx, latest.QueryCiphertext); err == nil && text == query {
			entry.ID = latest.ID
			entry.QueryCiphertext = latest.QueryCiphertext
			if err := s.history.Touch(ctx, &entry); err != nil {
				return models.QueryHistoryItem{}, err
			}
			return historyItem(entry, query), nil
		}
	}
	entry.ID = uuid.NewString()
	if entry.QueryCiphertext, err = s.encrypt(ctx, query); err != nil {
		return models.QueryHistoryItem{}, err
	}
	if err := s.history.Create(ctx, &entry); err != nil {
		return models.QueryHistoryItem{}, err
	}
	if err := s.history.Prune(ctx, ownerID, connectionID, MaxQueryHistoryEntries); err != nil {
		return models.QueryHistoryItem{}, err
	}
	return historyItem(entry, query), nil
}

func historyItem(e models.QueryHistoryEntry, query string) models.QueryHistoryItem {
	return models.QueryHistoryItem{
		ID: e.ID, Scope: e.Scope, Query: query, Status: e.Status,
		ElapsedMS: e.ElapsedMS, RowCount: e.RowCount, Statements: e.Statements, CreatedAt: e.CreatedAt,
	}
}

// List returns the user's history for a connection, newest first, matching
// the search text case-insensitively.
func (s *QueryHistoryService) List(ctx context.Context, ownerID, connectionID string, f HistoryFilter) (HistoryPage, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultHistoryPage
	}
	limit = min(limit, MaxHistoryPage)
	needle := strings.ToLower(strings.TrimSpace(f.Search))
	page := HistoryPage{Items: []models.QueryHistoryItem{}}
	// Without a search the store pages directly; a search decrypts batch by
	// batch, so memory stays bounded by the batch, not the whole history.
	batch := limit + 1
	if needle != "" {
		batch = historySearchBatch
	}
	q := store.HistoryQuery{Scope: f.Scope, Before: f.Before, Limit: batch}
	for {
		list, err := s.history.Page(ctx, ownerID, connectionID, q)
		if errors.Is(err, store.ErrNotFound) {
			return page, nil
		}
		if err != nil {
			return HistoryPage{}, err
		}
		for _, e := range list {
			query, err := s.decrypt(ctx, e.QueryCiphertext)
			if err != nil {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(query), needle) {
				continue
			}
			if len(page.Items) == limit {
				page.HasMore = true
				return page, nil
			}
			page.Items = append(page.Items, historyItem(e, query))
		}
		if len(list) < batch {
			return page, nil
		}
		q.Before = list[len(list)-1].ID
	}
}

func (s *QueryHistoryService) Delete(ctx context.Context, ownerID, connectionID, id string) error {
	e, err := s.history.Get(ctx, ownerID, id)
	if err != nil {
		return err
	}
	if e.ConnectionID != connectionID {
		return store.ErrNotFound
	}
	return s.history.Delete(ctx, ownerID, id)
}

func (s *QueryHistoryService) Clear(ctx context.Context, ownerID, connectionID string) error {
	return s.history.DeleteAll(ctx, ownerID, connectionID)
}

// ListSaved returns the user's saved queries for a connection, by name,
// matching the search text in the name or the query.
func (s *QueryHistoryService) ListSaved(ctx context.Context, ownerID, connectionID, search string) ([]models.SavedQueryItem, error) {
	list, err := s.saved.List(ctx, ownerID, connectionID)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	out := []models.SavedQueryItem{}
	for _, q := range list {
		query, err := s.decrypt(ctx, q.QueryCiphertext)
		if err != nil {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(q.Name), needle) && !strings.Contains(strings.ToLower(query), needle) {
			continue
		}
		out = append(out, savedItem(q, query))
	}
	return out, nil
}

func savedItem(q models.SavedQuery, query string) models.SavedQueryItem {
	return models.SavedQueryItem{ID: q.ID, Name: q.Name, Scope: q.Scope, Query: query, CreatedAt: q.CreatedAt, UpdatedAt: q.UpdatedAt}
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", nameError("Name is required.")
	case utf8.RuneCountInString(name) > MaxSavedQueryNameLen:
		return "", nameError(fmt.Sprintf("Name must be at most %d characters.", MaxSavedQueryNameLen))
	}
	return name, nil
}

func nameError(message string) error {
	return &plugin.ValidationError{Fields: []plugin.FieldError{{Field: "name", Path: "name", Message: message}}}
}

func (s *QueryHistoryService) validSaved(in SavedQueryInput) (SavedQueryInput, error) {
	name, err := validName(in.Name)
	if err != nil {
		return in, err
	}
	query, err := validQuery(in.Query)
	if err != nil {
		return in, err
	}
	scope, err := validScope(in.Scope)
	if err != nil {
		return in, err
	}
	return SavedQueryInput{Name: name, Scope: scope, Query: query}, nil
}

var errSavedNameTaken = fmt.Errorf("%w: a saved query with this name already exists", plugin.ErrConflict)

func nameTaken(list []models.SavedQuery, name, exceptID string) bool {
	for _, q := range list {
		if q.ID != exceptID && strings.EqualFold(q.Name, name) {
			return true
		}
	}
	return false
}

func (s *QueryHistoryService) CreateSaved(ctx context.Context, ownerID, connectionID string, in SavedQueryInput) (models.SavedQueryItem, error) {
	in, err := s.validSaved(in)
	if err != nil {
		return models.SavedQueryItem{}, err
	}
	list, err := s.saved.List(ctx, ownerID, connectionID)
	if err != nil {
		return models.SavedQueryItem{}, err
	}
	if nameTaken(list, in.Name, "") {
		return models.SavedQueryItem{}, errSavedNameTaken
	}
	if len(list) >= MaxSavedQueries {
		return models.SavedQueryItem{}, fmt.Errorf("%w: at most %d saved queries per connection", plugin.ErrInvalidInput, MaxSavedQueries)
	}
	now := s.now()
	q := models.SavedQuery{ID: uuid.NewString(), OwnerID: ownerID, ConnectionID: connectionID, Name: in.Name, Scope: in.Scope, CreatedAt: now, UpdatedAt: now}
	if q.QueryCiphertext, err = s.encrypt(ctx, in.Query); err != nil {
		return models.SavedQueryItem{}, err
	}
	if err := s.saved.Create(ctx, &q); err != nil {
		return models.SavedQueryItem{}, err
	}
	return savedItem(q, in.Query), nil
}

func (s *QueryHistoryService) UpdateSaved(ctx context.Context, ownerID, connectionID, id string, in SavedQueryInput) (models.SavedQueryItem, error) {
	in, err := s.validSaved(in)
	if err != nil {
		return models.SavedQueryItem{}, err
	}
	cur, err := s.saved.Get(ctx, ownerID, id)
	if err != nil {
		return models.SavedQueryItem{}, err
	}
	if cur.ConnectionID != connectionID {
		return models.SavedQueryItem{}, store.ErrNotFound
	}
	list, err := s.saved.List(ctx, ownerID, connectionID)
	if err != nil {
		return models.SavedQueryItem{}, err
	}
	if nameTaken(list, in.Name, id) {
		return models.SavedQueryItem{}, errSavedNameTaken
	}
	cur.Name, cur.Scope, cur.UpdatedAt = in.Name, in.Scope, s.now()
	if cur.QueryCiphertext, err = s.encrypt(ctx, in.Query); err != nil {
		return models.SavedQueryItem{}, err
	}
	if err := s.saved.Update(ctx, &cur); err != nil {
		return models.SavedQueryItem{}, err
	}
	return savedItem(cur, in.Query), nil
}

func (s *QueryHistoryService) DeleteSaved(ctx context.Context, ownerID, connectionID, id string) error {
	cur, err := s.saved.Get(ctx, ownerID, id)
	if err != nil {
		return err
	}
	if cur.ConnectionID != connectionID {
		return store.ErrNotFound
	}
	return s.saved.Delete(ctx, ownerID, id)
}
