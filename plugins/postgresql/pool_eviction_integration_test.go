package postgresql

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

func TestPostgreSQLBrowsingManyDatabasesKeepsPoolsCapped(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	s := connectIntegration(ctx, t, integrationConfig(ctx, t), nil)
	base, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	prefix := fmt.Sprintf("shellcn_pools_%d_", time.Now().UnixNano())
	var names []string
	for i := range maxDatabasePools + 4 {
		name := fmt.Sprintf("%s%02d", prefix, i)
		if _, err := base.Exec(ctx, `CREATE DATABASE `+name); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		names = append(names, name)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		for _, name := range names {
			_, _ = base.Exec(cleanup, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
		}
	})

	clock := time.Now()
	s.mu.Lock()
	s.now = func() time.Time { return clock }
	s.mu.Unlock()
	held, err := s.poolFor(ctx, names[0])
	if err != nil {
		t.Fatal(err)
	}
	conn, err := held.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	for _, name := range names[1:] {
		clock = clock.Add(time.Minute)
		route, end := context.WithCancel(ctx)
		pool, err := s.poolFor(route, name)
		if err != nil {
			t.Fatalf("browse %s: %v", name, err)
		}
		if _, err := pool.Exec(route, `SELECT 1`); err != nil {
			t.Fatalf("query %s: %v", name, err)
		}
		end()
	}

	s.mu.Lock()
	kept := keys(s.pools)
	s.mu.Unlock()
	if len(kept) > maxDatabasePools {
		t.Fatalf("session keeps %d pools: %v", len(kept), kept)
	}
	if !slices.Contains(kept, names[0]) || !slices.Contains(kept, names[len(names)-1]) {
		t.Fatalf("the pool in use or the one just browsed was evicted: %v", kept)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		var open int
		if err := base.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname LIKE $1`, prefix+"%").Scan(&open); err != nil {
			t.Fatal(err)
		}
		if open <= maxDatabasePools-1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d server connections stay open across %d browsed databases", open, len(names))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestPostgreSQLARouteKeepsItsPoolBetweenQueriesPastTheGrace(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	s := connectIntegration(ctx, t, integrationConfig(ctx, t), nil)
	base, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	prefix := fmt.Sprintf("shellcn_lease_%d_", time.Now().UnixNano())
	var names []string
	for i := range maxDatabasePools + 2 {
		name := fmt.Sprintf("%s%02d", prefix, i)
		if _, err := base.Exec(ctx, `CREATE DATABASE `+name); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		names = append(names, name)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		for _, name := range names {
			_, _ = base.Exec(cleanup, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
		}
	})
	clock := time.Now()
	s.mu.Lock()
	s.now = func() time.Time { return clock }
	s.mu.Unlock()
	advance := func(d time.Duration) { clock = clock.Add(d) }
	browse := func(name string) {
		t.Helper()
		route, end := context.WithCancel(ctx)
		defer end()
		pool, err := s.poolFor(route, name)
		if err != nil {
			t.Fatalf("browse %s: %v", name, err)
		}
		if _, err := pool.Exec(route, `SELECT 1`); err != nil {
			t.Fatalf("query %s: %v", name, err)
		}
	}

	route, end := context.WithCancel(ctx)
	defer end()
	held, err := s.poolFor(route, names[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := held.Exec(route, `SELECT 1`); err != nil {
		t.Fatal(err)
	}
	advance(poolEvictGrace + time.Second)
	for _, name := range names[1 : maxDatabasePools+1] {
		browse(name)
	}
	if _, err := held.Exec(route, `SELECT 2`); err != nil {
		t.Fatalf("the route's second query lost its pool: %v", err)
	}

	end()
	advance(poolIdleTTL + time.Second)
	browse(names[len(names)-1])
	s.mu.Lock()
	kept := keys(s.pools)
	s.mu.Unlock()
	if slices.Contains(kept, names[0]) {
		t.Fatalf("the pool stayed past the cap after its route ended: %v", kept)
	}
}
