package postgresql

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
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

	var serverVersion int
	if err := victim.QueryRow(ctx, `SELECT current_setting('server_version_num')::int`).Scan(&serverVersion); err != nil {
		t.Fatalf("server version: %v", err)
	}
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
	// The waiter is busy for 2 s before it queues on the lock, so its wait is
	// measured from the lock request (waitstart), not from the statement start.
	waiterStarted := time.Now()
	waitDone := make(chan error, 1)
	go func() {
		_, err := waiter.Exec(ctx, `DO $$ BEGIN PERFORM pg_sleep(2); PERFORM count(*) FROM shellcn_activity_lock; END $$`)
		waitDone <- err
	}()
	second := dial(ctx, t, dsn)
	secondPID := second.PgConn().PID()
	secondDone := make(chan error, 1)
	go func() {
		_, err := second.Exec(ctx, `DO $$ BEGIN PERFORM pg_sleep(2); PERFORM count(*) FROM shellcn_activity_lock; END $$`)
		secondDone <- err
	}()

	victimRow := waitForSession(ctx, t, func() (plugin.TableRow, bool) {
		out, err := call(rw, listSessions, map[string]string{"state": "active"})
		if err != nil {
			t.Fatalf("list active sessions: %v", err)
		}
		for _, r := range out.(plugin.Page[plugin.TableRow]).Items {
			if intValue(r["pid"]) == int64(victimPID) && intValue(r["blocking"]) == 2 {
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
	var blockerRows []plugin.TableRow
	for _, r := range blocking.(plugin.Page[plugin.TableRow]).Items {
		if intValue(r["pid"]) == int64(victimPID) {
			blockerRows = append(blockerRows, r)
		}
	}
	if len(blockerRows) != 1 {
		t.Fatalf("blocking should list blocker %d once, got %#v", victimPID, blocking)
	}
	if got := blockerRows[0]; intValue(got["waiting"]) != 2 || got["waiting_pids"] != fmt.Sprintf("%d, %d", min(waiterPID, secondPID), max(waiterPID, secondPID)) {
		t.Fatalf("blocker row should aggregate waiters %d and %d: %#v", waiterPID, secondPID, got)
	}
	// pg_locks.waitstart arrived in PG 14; older servers fall back to the
	// waiter's last state change, which includes its busy time.
	waited, sinceStart := floatValue(blockerRows[0]["waiting_seconds"]), time.Since(waiterStarted).Seconds()
	if waited <= 0 || waited > sinceStart+1 {
		t.Fatalf("waiting_seconds %.2f is not a wait time (statement started %.2f s ago)", waited, sinceStart)
	}
	if serverVersion >= 140000 && waited > sinceStart-1.5 {
		t.Fatalf("waiting_seconds %.2f counts the waiter's busy time (statement started %.2f s ago)", waited, sinceStart)
	}
	victimDetail, err := call(rw, sessionDetail, map[string]string{"pid": fmt.Sprint(victimPID)})
	if err != nil || intValue(victimDetail.(plugin.TableRow)["blocking"]) != 2 {
		t.Fatalf("victim detail should count the sessions it blocks: %#v, %v", victimDetail, err)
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
	if err := <-secondDone; err != nil {
		t.Fatalf("second waiter should proceed once the lock is released: %v", err)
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

// TestSessionSignalsFollowServerRules uses a monitoring role that can see
// every backend (pg_read_all_stats) but may only signal its own: superuser
// sessions are not offered, and a forced attempt is refused as forbidden.
func TestSessionSignalsFollowServerRules(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := integrationConfig(ctx, t)
	dsn := fmt.Sprintf("postgres://%s:%s@%s:%v/%s?sslmode=disable", cfg["username"], cfg["password"], cfg["host"], cfg["port"], cfg["database"])
	admin := dial(ctx, t, dsn)
	for _, stmt := range []string{
		`DROP ROLE IF EXISTS shellcn_monitor`,
		`CREATE ROLE shellcn_monitor LOGIN PASSWORD 'monitor-pass' IN ROLE pg_read_all_stats`,
	} {
		if _, err := admin.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		c := dial(context.Background(), t, dsn)
		_, _ = c.Exec(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = 'shellcn_monitor'`)
		_, _ = c.Exec(context.Background(), `DROP ROLE IF EXISTS shellcn_monitor`)
	})

	low := map[string]any{}
	for k, v := range cfg {
		low[k] = v
	}
	low["username"], low["password"], low["read_only"] = "shellcn_monitor", "monitor-pass", false
	sess, err := connect(ctx, plugin.ConnectConfig{Config: low, Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect as monitor: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	s := sess.(*Session)
	call := func(h plugin.Handler, params map[string]string) (any, error) {
		return h(plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, params, nil, nil))
	}

	superSleep := dial(ctx, t, dsn)
	superPID := superSleep.PgConn().PID()
	superDone := make(chan error, 1)
	go func() {
		_, err := superSleep.Exec(ctx, `SELECT pg_sleep(30)`)
		superDone <- err
	}()
	ownSleep := dial(ctx, t, fmt.Sprintf("postgres://shellcn_monitor:monitor-pass@%s:%v/%s?sslmode=disable", cfg["host"], cfg["port"], cfg["database"]))
	ownPID := ownSleep.PgConn().PID()
	ownDone := make(chan error, 1)
	go func() {
		_, err := ownSleep.Exec(ctx, `SELECT pg_sleep(30)`)
		ownDone <- err
	}()

	rows := map[int64]plugin.TableRow{}
	waitForSession(ctx, t, func() (plugin.TableRow, bool) {
		out, err := call(listSessions, map[string]string{"state": "active"})
		if err != nil {
			t.Fatalf("list as monitor: %v", err)
		}
		for _, r := range out.(plugin.Page[plugin.TableRow]).Items {
			rows[intValue(r["pid"])] = r
		}
		_, a := rows[int64(superPID)]
		_, b := rows[int64(ownPID)]
		return nil, a && b
	})
	if rows[int64(superPID)]["canSignal"] != false {
		t.Fatalf("a superuser session must not be offered to a non-superuser: %#v", rows[int64(superPID)])
	}
	if rows[int64(ownPID)]["canSignal"] != true {
		t.Fatalf("the role's own session should be signalable: %#v", rows[int64(ownPID)])
	}

	_, err = call(terminateSession, map[string]string{"pid": fmt.Sprint(superPID)})
	// PG 14+ says "permission denied", PG 13 "must be a superuser".
	if !errors.Is(err, plugin.ErrForbidden) || (!strings.Contains(err.Error(), "permission denied") && !strings.Contains(err.Error(), "must be a superuser")) {
		t.Fatalf("terminating a superuser session = %v, want forbidden with the server's reason", err)
	}
	var alive bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE pid = $1)`, superPID).Scan(&alive); err != nil || !alive {
		t.Fatalf("refused terminate must leave the superuser session alone: alive=%v err=%v", alive, err)
	}

	if _, err := call(cancelSession, map[string]string{"pid": fmt.Sprint(ownPID)}); err != nil {
		t.Fatalf("cancel own session: %v", err)
	}
	select {
	case err := <-ownDone:
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
			t.Fatalf("own query after cancel = %v, want query_canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not reach the role's own backend")
	}
	_, _ = admin.Exec(ctx, fmt.Sprintf(`SELECT pg_cancel_backend(%d)`, superPID))
	var pgErr *pgconn.PgError
	if err := <-superDone; !errors.As(err, &pgErr) || pgErr.Code != "57014" {
		t.Fatalf("superuser query = %v, want it running until the admin cancels it", err)
	}
}

func floatValue(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return float64(intValue(v))
}
