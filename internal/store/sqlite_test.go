package store

import (
	"context"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
)

func TestSQLiteDSN(t *testing.T) {
	cases := []struct {
		name        string
		dsn         string
		wantPragmas []string
		wantTxLock  string
	}{
		{
			name:        "bare path",
			dsn:         "shellcn.db",
			wantPragmas: []string{"busy_timeout(10000)", "journal_mode(WAL)", "synchronous(NORMAL)"},
			wantTxLock:  "immediate",
		},
		{
			name:        "memory keeps its journal",
			dsn:         "file::memory:?cache=shared",
			wantPragmas: []string{"busy_timeout(10000)", "synchronous(NORMAL)"},
			wantTxLock:  "immediate",
		},
		{
			name:        "explicit settings win",
			dsn:         "data.db?_pragma=journal_mode(DELETE)&_pragma=busy_timeout(1)&_txlock=deferred",
			wantPragmas: []string{"journal_mode(DELETE)", "busy_timeout(1)", "synchronous(NORMAL)"},
			wantTxLock:  "deferred",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := sqliteDSN(tc.dsn)
			if err != nil {
				t.Fatalf("sqliteDSN: %v", err)
			}
			path, query, _ := strings.Cut(got, "?")
			wantPath, _, _ := strings.Cut(tc.dsn, "?")
			if path != wantPath {
				t.Fatalf("path = %q, want %q", path, wantPath)
			}
			q, err := url.ParseQuery(query)
			if err != nil {
				t.Fatalf("parse %q: %v", got, err)
			}
			if !slices.Equal(q["_pragma"], tc.wantPragmas) {
				t.Fatalf("pragmas = %v, want %v", q["_pragma"], tc.wantPragmas)
			}
			if q.Get("_txlock") != tc.wantTxLock {
				t.Fatalf("_txlock = %q, want %q", q.Get("_txlock"), tc.wantTxLock)
			}
		})
	}
}

func TestSQLiteDSNRejectsSettingsThatDisableImmediateTransactions(t *testing.T) {
	for _, dsn := range []string{"data.db?_time_format=sqlite", "data.db?%zz"} {
		if _, err := sqliteDSN(dsn); err == nil {
			t.Errorf("sqliteDSN(%q) accepted", dsn)
		}
	}
}

func openFileSQLite(t *testing.T) *Store {
	t.Helper()
	s, err := Open(Config{Driver: DriverSQLite, DSN: filepath.Join(t.TempDir(), "wal.db")})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestOpenSQLiteAppliesPragmasOnEveryConnection(t *testing.T) {
	db := openFileSQLite(t).LiveStateLeases.(*gormLiveStateLeaseStore).db
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	conns := make([]interface{ Close() error }, 0, sqliteMaxOpenConns)
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	for range sqliteMaxOpenConns {
		conn, err := sqlDB.Conn(ctx)
		if err != nil {
			t.Fatalf("conn: %v", err)
		}
		conns = append(conns, conn)
		var mode string
		var busy int
		if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
			t.Fatalf("journal_mode = %q, %v; want wal", mode, err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil || busy != int(sqliteBusyTimeout.Milliseconds()) {
			t.Fatalf("busy_timeout = %d, %v; want %d", busy, err, sqliteBusyTimeout.Milliseconds())
		}
	}
}

func TestOpenSQLiteBeginsImmediate(t *testing.T) {
	db := openFileSQLite(t).LiveStateLeases.(*gormLiveStateLeaseStore).db
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	first, err := sqlDB.Begin()
	if err != nil {
		t.Fatalf("first begin: %v", err)
	}
	second := make(chan error, 1)
	go func() {
		tx, err := sqlDB.Begin()
		if err == nil {
			err = tx.Rollback()
		}
		second <- err
	}()
	select {
	case err := <-second:
		t.Fatalf("second BEGIN returned while the first held the write lock (err=%v); transactions are not IMMEDIATE", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := first.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if err := <-second; err != nil {
		t.Fatalf("second begin after release: %v", err)
	}
}

func TestOpenSharedMemorySQLiteSurvivesIdlePool(t *testing.T) {
	s, err := Open(Config{Driver: DriverSQLite, DSN: "file:idle-" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	db := s.LiveStateLeases.(*gormLiveStateLeaseStore).db
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if got := sqlDB.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("in-memory pool size = %d, want 1", got)
	}
	ctx := context.Background()
	for range 3 {
		if err := db.WithContext(ctx).Create(&models.LiveStateLease{Key: t.Name(), LeaseID: "x", ExpiresAt: time.Now().Add(time.Minute)}).Error; err != nil {
			t.Fatalf("write: %v", err)
		}
		if err := db.WithContext(ctx).Delete(&models.LiveStateLease{}, "lease_key = ?", t.Name()).Error; err != nil {
			t.Fatalf("delete: %v", err)
		}
	}
}
