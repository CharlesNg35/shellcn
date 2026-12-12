package store

import (
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
			got := sqliteDSN(tc.dsn)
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

func TestOpenSQLiteUsesWAL(t *testing.T) {
	s, err := Open(Config{Driver: DriverSQLite, DSN: filepath.Join(t.TempDir(), "wal.db")})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	db := s.LiveStateLeases.(*gormLiveStateLeaseStore).db
	var mode string
	if err := db.Raw("PRAGMA journal_mode").Scan(&mode).Error; err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
}
