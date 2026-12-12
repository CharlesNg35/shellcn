package postgresql

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

// TestSessionActivityIntegration drives the activity routes against a real
// server: a victim connection runs pg_sleep, a second one waits on its lock,
// and the cancel/terminate routes must really reach those backends.
func TestSessionActivityIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := integrationConfig(ctx, t)

	open := func(readOnly bool) *Session {
		c := map[string]any{}
		for k, v := range cfg {
			c[k] = v
		}
		c["read_only"] = readOnly
		sess, err := connect(ctx, plugin.ConnectConfig{Config: c, Net: plugintest.DirectTransport()})
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		t.Cleanup(func() { _ = sess.Close() })
		return sess.(*Session)
	}
	rw, ro := open(false), open(true)
	call := func(s *Session, h plugin.Handler, params map[string]string) (any, error) {
		return h(plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, params, nil, nil))
	}

	dsn := fmt.Sprintf("postgres://%s:%s@%s:%v/%s?sslmode=disable", cfg["username"], cfg["password"], cfg["host"], cfg["port"], cfg["database"])
	victim := dial(ctx, t, dsn)
	waiter := dial(ctx, t, dsn)
	if _, err := victim.Exec(ctx, `CREATE TABLE IF NOT EXISTS shellcn_activity_lock (id int)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() {
		c := dial(context.Background(), t, dsn)
		_, _ = c.Exec(context.Background(), `DROP TABLE IF EXISTS shellcn_activity_lock`)
	})
	victimPID := victim.PgConn().PID()
	waiterPID := waiter.PgConn().PID()

	victimTx, err := victim.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := victimTx.Exec(ctx, `LOCK TABLE shellcn_activity_lock IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock: %v", err)
	}
	sleepDone := make(chan error, 1)
	go func() {
		_, err := victimTx.Exec(ctx, `SELECT pg_sleep(30)`)
		sleepDone <- err
	}()
	waitDone := make(chan error, 1)
	go func() {
		_, err := waiter.Exec(ctx, `SELECT count(*) FROM shellcn_activity_lock`)
		waitDone <- err
	}()

	victimRow := waitForSession(ctx, t, func() (plugin.TableRow, bool) {
		out, err := call(rw, listSessions, map[string]string{"state": "active"})
		if err != nil {
			t.Fatalf("list active sessions: %v", err)
		}
		for _, r := range out.(plugin.Page[plugin.TableRow]).Items {
			if intValue(r["pid"]) == int64(victimPID) && intValue(r["blocking"]) == 1 {
				return r, true
			}
		}
		return nil, false
	})
	if victimRow["state"] != "active" || victimRow["canSignal"] != true {
		t.Fatalf("victim session row = %#v", victimRow)
	}

	blocking, err := call(rw, listBlocking, nil)
	if err != nil {
		t.Fatalf("blocking: %v", err)
	}
	found := false
	for _, r := range blocking.(plugin.Page[plugin.TableRow]).Items {
		if intValue(r["pid"]) == int64(victimPID) && intValue(r["waiting_pid"]) == int64(waiterPID) {
			found = true
		}
	}
	if !found {
		t.Fatalf("blocking chain %d -> %d missing: %#v", victimPID, waiterPID, blocking)
	}

	detail, err := call(rw, sessionDetail, map[string]string{"pid": fmt.Sprint(waiterPID)})
	if err != nil || detail.(plugin.TableRow)["blocked_by"] != fmt.Sprint(victimPID) {
		t.Fatalf("waiter detail = %#v, %v", detail, err)
	}
	locks, err := call(rw, sessionLocks, map[string]string{"pid": fmt.Sprint(waiterPID)})
	if err != nil || len(locks.(plugin.Page[plugin.TableRow]).Items) == 0 {
		t.Fatalf("waiter locks = %#v, %v", locks, err)
	}

	roRows, err := call(ro, listSessions, nil)
	if err != nil {
		t.Fatalf("read-only list: %v", err)
	}
	for _, r := range roRows.(plugin.Page[plugin.TableRow]).Items {
		if r["canSignal"] != false {
			t.Fatalf("read-only connection offers a signal: %#v", r)
		}
	}
	if _, err := call(ro, terminateSession, map[string]string{"pid": fmt.Sprint(victimPID)}); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("read-only terminate = %v, want forbidden", err)
	}

	if _, err := call(rw, cancelSession, map[string]string{"pid": fmt.Sprint(victimPID)}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	select {
	case err := <-sleepDone:
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
			t.Fatalf("victim query after cancel = %v, want query_canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not reach the victim backend")
	}
	if err := victim.Ping(ctx); err != nil {
		t.Fatalf("cancel must keep the victim connected: %v", err)
	}
	_ = victimTx.Rollback(ctx)
	if err := <-waitDone; err != nil {
		t.Fatalf("waiter should proceed once the lock is released: %v", err)
	}

	if _, err := call(rw, terminateSession, map[string]string{"pid": fmt.Sprint(victimPID)}); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for victim.Ping(ctx) == nil {
		if time.Now().After(deadline) {
			t.Fatal("terminate did not disconnect the victim backend")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := call(rw, terminateSession, map[string]string{"pid": fmt.Sprint(victimPID)}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("terminating an ended session = %v, want not found", err)
	}

	roles, err := call(rw, listRoles, nil)
	if err != nil || !pageHasName(roles.(plugin.Page[plugin.TableRow]), fmt.Sprint(cfg["username"])) {
		t.Fatalf("roles = %#v, %v", roles, err)
	}
	privs, err := call(rw, roleDatabases, map[string]string{"role": fmt.Sprint(cfg["username"])})
	if err != nil || len(privs.(plugin.Page[plugin.TableRow]).Items) == 0 {
		t.Fatalf("role databases = %#v, %v", privs, err)
	}
	if _, err := call(rw, activitySummary, nil); err != nil {
		t.Fatalf("summary: %v", err)
	}
}

func dial(ctx context.Context, t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func waitForSession(ctx context.Context, t *testing.T, find func() (plugin.TableRow, bool)) plugin.TableRow {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if r, ok := find(); ok {
			return r
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			t.Fatal("session never showed up in pg_stat_activity")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
