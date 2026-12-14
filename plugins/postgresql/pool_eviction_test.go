package postgresql

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func lazyPool(t *testing.T, database string) *pgxpool.Pool {
	t.Helper()
	pc, err := pgxpool.ParseConfig("postgres://u@127.0.0.1:1/" + database)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestEvictionKeepsTheCapOfLeastRecentlyUsedPools(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	now := start
	s := &Session{baseDB: "app", now: func() time.Time { return now }, pools: map[string]*cachedPool{}}
	s.pools["app"] = &cachedPool{pool: lazyPool(t, "app"), used: start}
	for i := range 12 {
		name := fmt.Sprintf("db%02d", i)
		s.pools[name] = &cachedPool{pool: lazyPool(t, name), used: start.Add(time.Duration(i) * time.Second)}
	}
	now = start.Add(time.Minute)

	evicted := s.evictLocked("db00")

	if len(s.pools) != maxDatabasePools {
		t.Fatalf("kept %d pools, want %d", len(s.pools), maxDatabasePools)
	}
	if len(evicted) != 13-maxDatabasePools {
		t.Fatalf("evicted %d pools", len(evicted))
	}
	for _, name := range []string{"app", "db00", "db07", "db11"} {
		if s.pools[name] == nil {
			t.Fatalf("%s was evicted; kept %v", name, keys(s.pools))
		}
	}
	for _, name := range []string{"db01", "db05"} {
		if s.pools[name] != nil {
			t.Fatalf("%s was kept over more recently used pools; kept %v", name, keys(s.pools))
		}
	}
}

func TestEvictionSparesPoolsUsedWithinTheGrace(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := &Session{baseDB: "app", now: func() time.Time { return now }, pools: map[string]*cachedPool{}}
	for i := range maxDatabasePools + 3 {
		name := fmt.Sprintf("db%02d", i)
		s.pools[name] = &cachedPool{pool: lazyPool(t, name), used: now.Add(-poolEvictGrace / 2)}
	}

	if evicted := s.evictLocked(""); len(evicted) != 0 {
		t.Fatalf("evicted %d pools a route may have just been handed", len(evicted))
	}
}

func TestEvictionClosesIdlePoolsUnderTheCap(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := &Session{baseDB: "app", now: func() time.Time { return now }, pools: map[string]*cachedPool{}}
	s.pools["app"] = &cachedPool{pool: lazyPool(t, "app"), used: now.Add(-time.Hour)}
	s.pools["old"] = &cachedPool{pool: lazyPool(t, "old"), used: now.Add(-poolIdleTTL - time.Second)}
	s.pools["recent"] = &cachedPool{pool: lazyPool(t, "recent"), used: now.Add(-time.Minute)}

	s.evictLocked("")

	if s.pools["old"] != nil || s.pools["app"] == nil || s.pools["recent"] == nil {
		t.Fatalf("kept %v, want app and recent", keys(s.pools))
	}
}

func TestARouteLeaseKeepsItsPoolPastTheGraceUntilTheRouteEnds(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := &Session{baseDB: "app", now: func() time.Time { return now }, pools: map[string]*cachedPool{}}
	held := &cachedPool{pool: lazyPool(t, "held"), used: now}
	s.pools["held"] = held
	route, end := context.WithCancel(t.Context())
	held.leaseLocked(route)
	held.leaseLocked(route)
	held.leaseLocked(context.Background())
	if len(held.leases) != 1 {
		t.Fatalf("leases %d, want the route's one", len(held.leases))
	}

	now = now.Add(poolIdleTTL + time.Minute)
	for i := range maxDatabasePools {
		name := fmt.Sprintf("db%02d", i)
		s.pools[name] = &cachedPool{pool: lazyPool(t, name), used: now.Add(-poolEvictGrace)}
	}
	s.evictLocked("db00")
	if s.pools["held"] == nil {
		t.Fatalf("a pool its route still runs on was evicted; kept %v", keys(s.pools))
	}

	end()
	s.evictLocked("db00")
	if s.pools["held"] != nil {
		t.Fatalf("the pool stayed idle past the TTL after its route ended; kept %v", keys(s.pools))
	}
}

func keys(m map[string]*cachedPool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
