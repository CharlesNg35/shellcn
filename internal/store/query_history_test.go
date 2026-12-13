package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
)

func testQueryHistory(t *testing.T, s *store.Store) {
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 5 {
		e := &models.QueryHistoryEntry{
			ID: fmt.Sprintf("h%d", i), OwnerID: "u1", ConnectionID: "c1",
			QueryCiphertext: []byte{byte(i)}, Status: models.QueryStatusOK, CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}
		if err := s.QueryHistory.Create(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.QueryHistory.Create(ctx, &models.QueryHistoryEntry{ID: "other", OwnerID: "u2", ConnectionID: "c1", CreatedAt: base}); err != nil {
		t.Fatal(err)
	}

	list, err := s.QueryHistory.Page(ctx, "u1", "c1", store.HistoryQuery{})
	if err != nil || len(list) != 5 || list[0].ID != "h4" || list[4].ID != "h0" {
		t.Fatalf("list = %+v, %v", list, err)
	}

	page, err := s.QueryHistory.Page(ctx, "u1", "c1", store.HistoryQuery{Before: "h3", Limit: 2})
	if err != nil || len(page) != 2 || page[0].ID != "h2" || page[1].ID != "h1" {
		t.Fatalf("page after h3 = %+v, %v", page, err)
	}
	if _, err := s.QueryHistory.Page(ctx, "u1", "c1", store.HistoryQuery{Before: "other"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("paging after another user's entry = %v", err)
	}
	if got, err := s.QueryHistory.Get(ctx, "u2", "h1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another user read %+v, %v", got, err)
	}

	touched := list[4]
	touched.Status = models.QueryStatusError
	touched.RowCount = 7
	touched.CreatedAt = base.Add(time.Hour)
	if err := s.QueryHistory.Touch(ctx, &touched); err != nil {
		t.Fatal(err)
	}
	list, _ = s.QueryHistory.Page(ctx, "u1", "c1", store.HistoryQuery{})
	if list[0].ID != "h0" || list[0].Status != models.QueryStatusError || list[0].RowCount != 7 {
		t.Fatalf("touch did not move the entry up: %+v", list[0])
	}

	if err := s.QueryHistory.Prune(ctx, "u1", "c1", 2); err != nil {
		t.Fatal(err)
	}
	list, _ = s.QueryHistory.Page(ctx, "u1", "c1", store.HistoryQuery{})
	if len(list) != 2 || list[0].ID != "h0" || list[1].ID != "h4" {
		t.Fatalf("prune kept %+v", list)
	}

	if err := s.QueryHistory.Delete(ctx, "u1", "other"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleting another user's entry = %v", err)
	}
	if err := s.QueryHistory.Delete(ctx, "u1", "h4"); err != nil {
		t.Fatal(err)
	}
	if err := s.QueryHistory.DeleteAll(ctx, "u1", "c1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.QueryHistory.Page(ctx, "u1", "c1", store.HistoryQuery{}); len(list) != 0 {
		t.Fatalf("delete all left %+v", list)
	}
	if list, _ := s.QueryHistory.Page(ctx, "u2", "c1", store.HistoryQuery{}); len(list) != 1 {
		t.Fatalf("delete all touched another user: %+v", list)
	}
	if err := s.QueryHistory.Create(ctx, &models.QueryHistoryEntry{ID: "kept", OwnerID: "u2", ConnectionID: "c2", CreatedAt: base}); err != nil {
		t.Fatal(err)
	}
	if err := s.QueryHistory.DeleteByConnection(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.QueryHistory.Page(ctx, "u2", "c1", store.HistoryQuery{}); len(list) != 0 {
		t.Fatalf("connection cleanup left %+v", list)
	}
	if list, _ := s.QueryHistory.Page(ctx, "u2", "c2", store.HistoryQuery{}); len(list) != 1 {
		t.Fatalf("connection cleanup touched another connection: %+v", list)
	}
}

func testSavedQueries(t *testing.T, s *store.Store) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, q := range []models.SavedQuery{
		{ID: "s1", OwnerID: "u1", ConnectionID: "c1", Name: "b", QueryCiphertext: []byte("x"), CreatedAt: now, UpdatedAt: now},
		{ID: "s2", OwnerID: "u1", ConnectionID: "c1", Name: "a", QueryCiphertext: []byte("y"), CreatedAt: now, UpdatedAt: now},
		{ID: "s3", OwnerID: "u2", ConnectionID: "c1", Name: "c", CreatedAt: now, UpdatedAt: now},
	} {
		if err := s.SavedQueries.Create(ctx, &q); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.SavedQueries.List(ctx, "u1", "c1")
	if err != nil || len(list) != 2 || list[0].Name != "a" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if _, err := s.SavedQueries.Get(ctx, "u1", "s3"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get another user's query = %v", err)
	}
	upd := models.SavedQuery{ID: "s1", OwnerID: "u1", Name: "renamed", QueryCiphertext: []byte("z"), UpdatedAt: now.Add(time.Minute)}
	if err := s.SavedQueries.Update(ctx, &upd); err != nil {
		t.Fatal(err)
	}
	got, _ := s.SavedQueries.Get(ctx, "u1", "s1")
	if got.Name != "renamed" || string(got.QueryCiphertext) != "z" || got.ConnectionID != "c1" {
		t.Fatalf("update = %+v", got)
	}
	if err := s.SavedQueries.Update(ctx, &models.SavedQuery{ID: "s3", OwnerID: "u1", Name: "x"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update another user's query = %v", err)
	}
	if err := s.SavedQueries.Delete(ctx, "u1", "s3"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete another user's query = %v", err)
	}
	if err := s.SavedQueries.Delete(ctx, "u1", "s1"); err != nil {
		t.Fatal(err)
	}
}
