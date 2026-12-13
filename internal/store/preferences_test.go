package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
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
	limited := models.Preference{UserID: "u1", Key: "files.new", Value: `1`}
	if err := s.Preferences.Put(ctx, &limited, 5); !errors.Is(err, store.ErrLimitReached) {
		t.Fatalf("a sixth own key over a cap of 5 = %v", err)
	}
	if err := s.Preferences.Put(ctx, &limited, 6); err != nil {
		t.Fatalf("a sixth own key under a cap of 6: %v", err)
	}
	existing := models.Preference{UserID: "u1", Key: "files.new", Value: `2`}
	if err := s.Preferences.Put(ctx, &existing, 1); err != nil {
		t.Fatalf("updating a key at the cap: %v", err)
	}
	onC1 := models.Preference{UserID: "u1", Key: "@c1/second", ConnectionID: "c1", Value: `1`}
	if err := s.Preferences.Put(ctx, &onC1, 2); err != nil {
		t.Fatalf("connection keys are capped apart from own keys: %v", err)
	}

	update := models.Preference{UserID: "u1", Key: "dashboard.c1.main", Value: `{"a":2}`}
	if err := s.Preferences.Set(ctx, &update); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Preferences.Get(ctx, "u1", "dashboard.c1.main"); got.Value != `{"a":2}` {
		t.Fatalf("after update = %+v", got)
	}
	if all, _ := s.Preferences.List(ctx, "u1", "", ""); len(all) != 6 {
		t.Fatalf("an update added a row: %d", len(all))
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

	var wg sync.WaitGroup
	var accepted atomic.Int64
	for i := range 12 {
		wg.Go(func() {
			p := models.Preference{UserID: "racer", Key: fmt.Sprintf("race.k%d", i), Value: `1`}
			if s.Preferences.Put(ctx, &p, 5) == nil {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if raced, _ := s.Preferences.List(ctx, "racer", "", ""); accepted.Load() != 5 || len(raced) != 5 {
		t.Fatalf("concurrent puts over a cap of 5: accepted %d, stored %d", accepted.Load(), len(raced))
	}
}
