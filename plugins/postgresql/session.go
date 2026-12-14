package postgresql

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Session brokers a PostgreSQL connection. A connection can browse every
// database in the cluster, so pools are opened lazily per database (keyed by
// name) and reused; the configured database is the default when none is named.
type Session struct {
	plugin.NoChannels
	opts   options
	net    plugin.NetTransport
	baseDB string

	mu       sync.Mutex
	pools    map[string]*pgxpool.Pool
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
		pools:    map[string]*pgxpool.Pool{},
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
	if pool := s.pools[database]; pool != nil {
		s.mu.Unlock()
		return pool, nil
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
	defer s.mu.Unlock()
	if existing := s.pools[database]; existing != nil {
		pool.Close()
		return existing, nil
	}
	s.pools[database] = pool
	return pool, nil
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
	pool := s.pools[database]
	delete(s.pools, database)
	s.mu.Unlock()
	if pool != nil {
		pool.Close()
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
	s.pools = map[string]*pgxpool.Pool{}
	s.mu.Unlock()
	for _, pool := range pools {
		pool.Close()
	}
	return nil
}

const readOnlyReason = "This connection is read-only. Turn off read-only mode in its settings to make changes."

// readOnlyOpen are the changing routes a read-only connection keeps: the
// console runs each statement in a read-only transaction, and cancelling
// one's own query changes nothing.
var readOnlyOpen = map[string]bool{"postgresql.query": true, "postgresql.query.cancel": true}

// readOnlyBlocked lists every other changing route; it is built once, as the
// core consults it on each request.
var readOnlyBlocked = sync.OnceValue(func() map[string]string {
	blocked := map[string]string{}
	for _, route := range (&Plugin{}).Routes() {
		if route.Risk == plugin.RiskSafe || readOnlyOpen[route.ID] {
			continue
		}
		blocked[route.ID] = readOnlyReason
	}
	return blocked
})

// BlockedRoutes refuses those routes on a read-only connection, so panels
// hide their actions and open editors read-only.
func (s *Session) BlockedRoutes() map[string]string {
	if !s.opts.ReadOnly {
		return nil
	}
	return readOnlyBlocked()
}
