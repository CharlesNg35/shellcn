package postgresql

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A session keeps at most maxDatabasePools pools, the configured database's
// included, so browsing many databases cannot hold max_connections' worth of
// server connections. A pool unused for poolIdleTTL is closed; past the cap
// the least recently used one is, once it has been idle for poolEvictGrace so
// a pool a route was just handed is never closed under it.
const (
	maxDatabasePools = 8
	poolIdleTTL      = 10 * time.Minute
	poolEvictGrace   = 30 * time.Second
)

type cachedPool struct {
	pool *pgxpool.Pool
	used time.Time
}

// Session brokers a PostgreSQL connection. A connection can browse every
// database in the cluster, so pools are opened lazily per database (keyed by
// name) and reused; the configured database is the default when none is named.
type Session struct {
	plugin.NoChannels
	opts   options
	net    plugin.NetTransport
	baseDB string
	now    func() time.Time

	mu       sync.Mutex
	pools    map[string]*cachedPool
	requests *sqldb.RequestRegistry
}

func connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	opts, err := parseOptions(cfg)
	if err != nil {
		return nil, err
	}
	s := &Session{
		opts:     opts,
		net:      cfg.Net,
		baseDB:   opts.Database,
		now:      time.Now,
		pools:    map[string]*cachedPool{},
		requests: sqldb.NewRequestRegistry(),
	}
	if _, err := s.poolFor(ctx, opts.Database); err != nil {
		return nil, err
	}
	return s, nil
}

func unwrap(sess plugin.Session) (*Session, error) {
	return plugin.SessionAs[*Session](sess, fmt.Errorf("%w: PostgreSQL session unavailable", plugin.ErrUnavailable))
}

// poolFor returns the pool for the named database, opening and caching it on
// first use. An empty name resolves to the connection's configured database.
func (s *Session) poolFor(ctx context.Context, database string) (*pgxpool.Pool, error) {
	database = strings.TrimSpace(database)
	if database == "" {
		database = s.baseDB
	}
	s.mu.Lock()
	if cached := s.pools[database]; cached != nil {
		cached.used = s.now()
		evicted := s.evictLocked(database)
		s.mu.Unlock()
		closePools(evicted)
		return cached.pool, nil
	}
	s.mu.Unlock()

	pc, err := poolConfig(s.opts, s.net)
	if err != nil {
		return nil, err
	}
	pc.ConnConfig.Database = database
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, connectError("open PostgreSQL pool", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, connectError(fmt.Sprintf("PostgreSQL ping %q", database), err)
	}

	s.mu.Lock()
	if existing := s.pools[database]; existing != nil {
		existing.used = s.now()
		s.mu.Unlock()
		pool.Close()
		return existing.pool, nil
	}
	s.pools[database] = &cachedPool{pool: pool, used: s.now()}
	evicted := s.evictLocked(database)
	s.mu.Unlock()
	closePools(evicted)
	return pool, nil
}

// evictLocked removes the pools to close: those idle past poolIdleTTL, then
// least recently used ones while over the cap. The configured database's
// pool, the one just handed out, and pools with a connection in use stay.
func (s *Session) evictLocked(keep string) []*pgxpool.Pool {
	now := s.now()
	var out []*pgxpool.Pool
	evictable := func(name string, c *cachedPool, idle time.Duration) bool {
		return name != keep && name != s.baseDB && now.Sub(c.used) >= idle && c.pool.Stat().AcquiredConns() == 0
	}
	for name, c := range s.pools {
		if evictable(name, c, poolIdleTTL) {
			delete(s.pools, name)
			out = append(out, c.pool)
		}
	}
	for len(s.pools) > maxDatabasePools {
		victim := ""
		for name, c := range s.pools {
			if evictable(name, c, poolEvictGrace) && (victim == "" || c.used.Before(s.pools[victim].used)) {
				victim = name
			}
		}
		if victim == "" {
			break
		}
		out = append(out, s.pools[victim].pool)
		delete(s.pools, victim)
	}
	return out
}

// closePools closes pools off the caller's path: Close waits for any
// connection still checked out.
func closePools(pools []*pgxpool.Pool) {
	for _, p := range pools {
		plugin.Go("postgresql pool close", p.Close)
	}
}

// closePool closes and forgets the cached pool for a database (e.g. before
// dropping it, since an open connection blocks DROP DATABASE). The base pool is
// never closed this way.
func (s *Session) closePool(database string) {
	database = strings.TrimSpace(database)
	if database == "" || database == s.baseDB {
		return
	}
	s.mu.Lock()
	cached := s.pools[database]
	delete(s.pools, database)
	s.mu.Unlock()
	if cached != nil {
		cached.pool.Close()
	}
}

func (s *Session) HealthCheck(ctx context.Context) error {
	pool, err := s.poolFor(ctx, s.baseDB)
	if err != nil {
		return err
	}
	if err := pool.Ping(ctx); err != nil {
		return connectError("PostgreSQL ping", err)
	}
	return nil
}

// connConfig is the configuration of a standalone connection to database
// (empty means the configured one), used for pinned query-editor connections.
func (s *Session) connConfig(database string) (*pgx.ConnConfig, error) {
	pc, err := poolConfig(s.opts, s.net)
	if err != nil {
		return nil, err
	}
	cfg := pc.ConnConfig.Copy()
	if database = strings.TrimSpace(database); database != "" {
		cfg.Database = database
	}
	return cfg, nil
}

func (s *Session) Close() error {
	s.requests.Close()
	s.mu.Lock()
	pools := s.pools
	s.pools = map[string]*cachedPool{}
	s.mu.Unlock()
	for _, cached := range pools {
		cached.pool.Close()
	}
	return nil
}
