package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
)

func testPreferences(t *testing.T, s *store.Store) {
	ctx := context.Background()
	for _, p := range []models.Preference{
		{UserID: "u1", Key: "dashboard.c1.main", Value: `{"a":1}`},
		{UserID: "u1", Key: "dashboard.c2.main", Value: `[]`},
		{UserID: "u1", Key: "files.a_b", Value: `"literal underscore"`},
		{UserID: "u1", Key: "files.aXb", Value: `"wildcard match"`},
		{UserID: "u1", Key: "desktop.display", Value: `true`},
		{UserID: "u2", Key: "dashboard.c1.main", Value: `{"b":2}`},
		{UserID: "u1", Key: "@c1/dashboard.main", ConnectionID: "c1", Value: `{"c":3}`},
		{UserID: "u2", Key: "@c1/dashboard.main", ConnectionID: "c1", Value: `{"c":4}`},
		{UserID: "u1", Key: "@c2/dashboard.main", ConnectionID: "c2", Value: `{"c":5}`},
	} {
		if err := s.Preferences.Set(ctx, &p); err != nil {
			t.Fatalf("set %s: %v", p.Key, err)
		}
	}

	got, err := s.Preferences.Get(ctx, "u1", "dashboard.c1.main")
	if err != nil || got.Value != `{"a":1}` || got.UpdatedAt.IsZero() {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := s.Preferences.Get(ctx, "u3", "dashboard.c1.main"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another user's key = %v", err)
	}

	list, err := s.Preferences.List(ctx, "u1", "", "dashboard.")
	if err != nil || len(list) != 2 || list[0].Key != "dashboard.c1.main" || list[1].Key != "dashboard.c2.main" {
		t.Fatalf("prefix list = %+v, %v", list, err)
	}
	literal, err := s.Preferences.List(ctx, "u1", "", "files.a_")
	if err != nil || len(literal) != 1 || literal[0].Key != "files.a_b" {
		t.Fatalf("an underscore in the prefix must match itself only: %+v, %v", literal, err)
	}
	all, err := s.Preferences.List(ctx, "u1", "", "")
	if err != nil || len(all) != 5 {
		t.Fatalf("full list = %+v, %v", all, err)
	}
	onConn, err := s.Preferences.List(ctx, "u1", "c1", "@c1/")
	if err != nil || len(onConn) != 1 || onConn[0].Value != `{"c":3}` {
		t.Fatalf("connection list = %+v, %v", onConn, err)
	}
	if n, err := s.Preferences.Count(ctx, "u1"); err != nil || n != 7 {
		t.Fatalf("count u1 = %d, %v", n, err)
	}

	update := models.Preference{UserID: "u1", Key: "dashboard.c1.main", Value: `{"a":2}`}
	if err := s.Preferences.Set(ctx, &update); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Preferences.Get(ctx, "u1", "dashboard.c1.main"); got.Value != `{"a":2}` {
		t.Fatalf("after update = %+v", got)
	}
	if n, _ := s.Preferences.Count(ctx, "u1"); n != 7 {
		t.Fatalf("an update added a row: %d", n)
	}

	if err := s.Preferences.Delete(ctx, "u1", "dashboard.c1.main"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Preferences.Get(ctx, "u1", "dashboard.c1.main"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("after delete = %v", err)
	}
	if got, err := s.Preferences.Get(ctx, "u2", "dashboard.c1.main"); err != nil || got.Value != `{"b":2}` {
		t.Fatalf("delete touched another user: %+v, %v", got, err)
	}

	if err := s.Preferences.DeleteByConnection(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"u1", "u2"} {
		if _, err := s.Preferences.Get(ctx, user, "@c1/dashboard.main"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%s kept a deleted connection's preference: %v", user, err)
		}
	}
	if _, err := s.Preferences.Get(ctx, "u1", "@c2/dashboard.main"); err != nil {
		t.Fatalf("another connection's preference went too: %v", err)
	}
	if _, err := s.Preferences.Get(ctx, "u1", "desktop.display"); err != nil {
		t.Fatalf("a preference on no connection went too: %v", err)
	}
}
