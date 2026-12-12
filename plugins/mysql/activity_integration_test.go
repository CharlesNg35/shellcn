package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

// TestProcesslistIntegration drives the activity routes against a real server:
// a holder keeps a row lock, a waiter blocks on it, and KILL QUERY / KILL
// CONNECTION must really reach those threads.
func TestProcesslistIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_MYSQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MYSQL_INTEGRATION=1 to run against MySQL or MariaDB")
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

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%v)/%s", cfg["username"], cfg["password"], cfg["host"], cfg["port"], cfg["database"])
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS shellcn_activity_lock (id INT PRIMARY KEY, v INT) ENGINE=InnoDB`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(context.Background(), `DROP TABLE IF EXISTS shellcn_activity_lock`) })
	if _, err := db.ExecContext(ctx, `REPLACE INTO shellcn_activity_lock VALUES (1, 0)`); err != nil {
		t.Fatalf("seed row: %v", err)
	}

	holder, holderID := pinned(ctx, t, db)
	waiter, waiterID := pinned(ctx, t, db)
	if _, err := holder.ExecContext(ctx, `START TRANSACTION`); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := holder.ExecContext(ctx, `UPDATE shellcn_activity_lock SET v = 1 WHERE id = 1`); err != nil {
		t.Fatalf("lock row: %v", err)
	}
	waitDone := make(chan error, 1)
	go func() {
		_, err := waiter.ExecContext(ctx, `UPDATE shellcn_activity_lock SET v = 2 WHERE id = 1`)
		waitDone <- err
	}()

	deadline := time.Now().Add(10 * time.Second)
	var waiterRow plugin.TableRow
	for waiterRow == nil {
		out, err := call(rw, listProcesses, map[string]string{"state": "active"})
		if err != nil {
			t.Fatalf("active processlist: %v", err)
		}
		for _, r := range out.(plugin.Page[plugin.TableRow]).Items {
			if intValue(r["id"]) == waiterID && fmt.Sprint(r["trx_state"]) == "LOCK WAIT" {
				waiterRow = r
			}
		}
		if waiterRow == nil {
			if time.Now().After(deadline) {
				t.Fatalf("waiter %d never showed up waiting: %#v", waiterID, out)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if waiterRow["canKill"] != true {
		t.Fatalf("waiter row = %#v", waiterRow)
	}

	all, err := call(rw, listProcesses, nil)
	if err != nil {
		t.Fatalf("processlist: %v", err)
	}
	foundHolder := false
	for _, r := range all.(plugin.Page[plugin.TableRow]).Items {
		if intValue(r["id"]) == holderID {
			foundHolder = r["command"] == "Sleep" && r["trx_state"] == "RUNNING"
		}
	}
	if !foundHolder {
		t.Fatalf("idle holder %d with an open transaction missing from the full processlist", holderID)
	}

	waits, err := call(rw, listLockWaits, nil)
	if err != nil {
		t.Fatalf("lock waits: %v", err)
	}
	chain := false
	for _, r := range waits.(plugin.Page[plugin.TableRow]).Items {
		if intValue(r["id"]) == holderID && intValue(r["waiting_id"]) == waiterID {
			chain = true
		}
	}
	if !chain {
		t.Fatalf("lock wait %d -> %d missing: %#v", holderID, waiterID, waits)
	}

	roRows, err := call(ro, listProcesses, nil)
	if err != nil {
		t.Fatalf("read-only processlist: %v", err)
	}
	for _, r := range roRows.(plugin.Page[plugin.TableRow]).Items {
		if r["canKill"] != false {
			t.Fatalf("read-only connection offers a kill: %#v", r)
		}
	}
	if _, err := call(ro, killConnection, map[string]string{"id": fmt.Sprint(holderID)}); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("read-only kill = %v, want forbidden", err)
	}

	if _, err := call(rw, killQuery, map[string]string{"id": fmt.Sprint(waiterID)}); err != nil {
		t.Fatalf("kill query: %v", err)
	}
	select {
	case err := <-waitDone:
		var me *mysqldriver.MySQLError
		if !errors.As(err, &me) || me.Number != 1317 {
			t.Fatalf("waiter after KILL QUERY = %v, want 1317 query interrupted", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("KILL QUERY did not reach the waiter")
	}
	if err := waiter.PingContext(ctx); err != nil {
		t.Fatalf("KILL QUERY must keep the connection: %v", err)
	}

	if _, err := call(rw, killConnection, map[string]string{"id": fmt.Sprint(holderID)}); err != nil {
		t.Fatalf("kill connection: %v", err)
	}
	if _, err := holder.ExecContext(ctx, `SELECT 1`); err == nil {
		t.Fatal("KILL CONNECTION left the holder connected")
	}
	var v int
	if err := db.QueryRowContext(ctx, `SELECT v FROM shellcn_activity_lock WHERE id = 1`).Scan(&v); err != nil || v != 0 {
		t.Fatalf("killed holder's update should roll back: v=%d err=%v", v, err)
	}
	if _, err := call(rw, killConnection, map[string]string{"id": fmt.Sprint(holderID)}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("killing an ended connection = %v, want not found", err)
	}

	grants, err := call(rw, userGrants, map[string]string{"user": "root", "host": "%"})
	if err != nil || len(grants.(plugin.Page[plugin.TableRow]).Items) == 0 {
		t.Fatalf("root grants = %#v, %v", grants, err)
	}
	if _, err := call(rw, userGrants, map[string]string{"user": "nobody' OR '1", "host": "%"}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("unknown account grants = %v, want not found", err)
	}
	if _, err := call(rw, activitySummary, nil); err != nil {
		t.Fatalf("summary: %v", err)
	}
}

func pinned(ctx context.Context, t *testing.T, db *sql.DB) (*sql.Conn, int64) {
	t.Helper()
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("conn: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	var id int64
	if err := c.QueryRowContext(ctx, `SELECT CONNECTION_ID()`).Scan(&id); err != nil {
		t.Fatalf("connection id: %v", err)
	}
	return c, id
}
