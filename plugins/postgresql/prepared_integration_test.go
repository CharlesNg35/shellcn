package postgresql

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestPostgreSQLPreparedTransactionsIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cfg := integrationConfig(ctx, t)
	s := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false})
	base, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	suffix := time.Now().UnixNano()
	db := fmt.Sprintf("it_prepared_%d", suffix)
	if _, err := base.Exec(ctx, "CREATE DATABASE "+db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		rows, _ := base.Query(cleanup, `SELECT gid FROM pg_prepared_xacts WHERE database = $1`, db)
		var gids []string
		for rows != nil && rows.Next() {
			var gid string
			_ = rows.Scan(&gid)
			gids = append(gids, gid)
		}
		other, err := s.poolFor(cleanup, db)
		for _, gid := range gids {
			if err == nil {
				_, _ = other.Exec(cleanup, "ROLLBACK PREPARED "+quoteLiteral(gid))
			}
		}
		s.closePool(db)
		_, _ = base.Exec(cleanup, "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)")
	})
	pool, err := s.poolFor(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "CREATE TABLE ledger (n int)"); err != nil {
		t.Fatal(err)
	}
	prepare := func(gid string) {
		t.Helper()
		conn, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		if _, err := conn.Exec(ctx, "BEGIN; INSERT INTO ledger VALUES (1); PREPARE TRANSACTION "+quoteLiteral(gid)); err != nil {
			t.Fatalf("prepare %q: %v", gid, err)
		}
	}
	rc := func(sess *Session, gid string) *plugin.RequestContext {
		var query url.Values
		if gid != "" {
			query = url.Values{"p.gid": {gid}}
		}
		return plugin.NewRequestContext(ctx, plugin.User{ID: "u1", Username: "admin"}, sess, nil, query, nil)
	}
	listed := func(sess *Session, gid string) plugin.TableRow {
		t.Helper()
		page, err := listPrepared(rc(sess, ""))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.(plugin.Page[plugin.TableRow]).Items {
			if r["gid"] == gid {
				return r
			}
		}
		return nil
	}
	count := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM ledger").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	keep := fmt.Sprintf("it keep/it's %d", suffix)
	prepare(keep)
	row := listed(s, keep)
	if row == nil || row["database"] != db || row["canResolve"] != true || row["_id"] != keep {
		t.Fatalf("listed prepared transaction = %#v", row)
	}
	readOnly := connectIntegration(ctx, t, cfg, map[string]any{"read_only": true})
	if r := listed(readOnly, keep); r == nil || r["canResolve"] != false {
		t.Fatalf("a read-only connection may resolve: %#v", r)
	}
	if _, err := commitPrepared(rc(readOnly, keep)); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("read-only commit: %v", err)
	}
	committing := rc(s, keep)
	if _, err := commitPrepared(committing); err != nil {
		t.Fatalf("commit from another database: %v", err)
	}
	if d := committing.AuditDetails(); d["database"] != db || d["owner"] == "" || d["xid"] == "" {
		t.Fatalf("audit details %v, want the database, owner and xid", d)
	}
	if n := count(); n != 1 || listed(s, keep) != nil {
		t.Fatalf("after commit: %d rows, still listed %v", n, listed(s, keep) != nil)
	}

	drop := fmt.Sprintf("it drop %d", suffix)
	prepare(drop)
	if _, err := rollbackPrepared(rc(s, drop)); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if n := count(); n != 1 || listed(s, drop) != nil {
		t.Fatalf("after rollback: %d rows, still listed %v", n, listed(s, drop) != nil)
	}
	if _, err := rollbackPrepared(rc(s, drop)); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("resolving it again: %v", err)
	}
	if _, err := commitPrepared(rc(s, "")); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("no gid: %v", err)
	}
}

func quoteLiteral(s string) string {
	out := "'"
	for _, r := range s {
		if r == '\'' {
			out += "''"
			continue
		}
		out += string(r)
	}
	return out + "'"
}
