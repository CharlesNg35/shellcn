package store

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	sqliteBusyTimeout = 10 * time.Second
	// SQLite has one writer at a time; a small pool queues writers in Go
	// rather than in SQLite's sleeping busy handler.
	sqliteMaxOpenConns = 4
)

// sqliteDSN adds the pragmas a concurrent server needs. WAL lets readers run
// alongside the single writer; immediate transactions take the write lock up
// front so the busy timeout applies, instead of failing on a lock upgrade.
// Settings already present in dsn win.
func sqliteDSN(dsn string) (string, error) {
	path, query, _ := strings.Cut(dsn, "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		return "", fmt.Errorf("sqlite dsn: %w", err)
	}
	// The driver stops reading parameters after _time_format, so _txlock
	// would be silently dropped and writers would fail busy again.
	if q.Has("_time_format") {
		return "", fmt.Errorf("sqlite dsn: _time_format is not supported (it disables _txlock in the driver)")
	}
	pragmas := q["_pragma"]
	has := func(name string) bool {
		for _, p := range pragmas {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(p)), name) {
				return true
			}
		}
		return false
	}
	if !has("busy_timeout") {
		q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", sqliteBusyTimeout.Milliseconds()))
	}
	if !has("journal_mode") && !isSQLiteMemory(dsn) {
		q.Add("_pragma", "journal_mode(WAL)")
	}
	if !has("synchronous") {
		q.Add("_pragma", "synchronous(NORMAL)")
	}
	if q.Get("_txlock") == "" {
		q.Set("_txlock", "immediate")
	}
	return path + "?" + q.Encode(), nil
}

func isSQLiteMemory(dsn string) bool {
	path, query, _ := strings.Cut(dsn, "?")
	q, _ := url.ParseQuery(query)
	return strings.Contains(path, ":memory:") || q.Get("mode") == "memory"
}

// configureSQLitePool sizes the pool. A file database keeps a few warm
// connections, since each new one re-runs its pragmas. An in-memory database
// lives only as long as a connection holds it (and a private one exists per
// connection), so it gets exactly one connection that never expires.
func configureSQLitePool(db *gorm.DB, dsn string) error {
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("sqlite pool: %w", err)
	}
	if isSQLiteMemory(dsn) {
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
		sqlDB.SetConnMaxIdleTime(0)
		sqlDB.SetConnMaxLifetime(0)
		return nil
	}
	sqlDB.SetMaxOpenConns(sqliteMaxOpenConns)
	sqlDB.SetMaxIdleConns(sqliteMaxOpenConns)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	return nil
}
