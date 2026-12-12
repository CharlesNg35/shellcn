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
func sqliteDSN(dsn string) string {
	path, query, _ := strings.Cut(dsn, "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		return dsn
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
	if !has("journal_mode") && !isSQLiteMemory(path, q) {
		q.Add("_pragma", "journal_mode(WAL)")
	}
	if !has("synchronous") {
		q.Add("_pragma", "synchronous(NORMAL)")
	}
	if q.Get("_txlock") == "" {
		q.Set("_txlock", "immediate")
	}
	return path + "?" + q.Encode()
}

func isSQLiteMemory(path string, q url.Values) bool {
	return strings.Contains(path, ":memory:") || q.Get("mode") == "memory"
}

// configurePool keeps SQLite connections warm: each new connection re-runs its
// pragmas, and churn under bursty load costs more than a few idle handles.
func configurePool(db *gorm.DB, driver Driver) error {
	if driver != DriverSQLite && driver != "" {
		return nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("sqlite pool: %w", err)
	}
	sqlDB.SetMaxOpenConns(sqliteMaxOpenConns)
	sqlDB.SetMaxIdleConns(sqliteMaxOpenConns)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	return nil
}
