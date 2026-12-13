package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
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
	second, secondID := pinned(ctx, t, db)
	secondDone := make(chan error, 1)
	go func() {
		_, err := second.ExecContext(ctx, `UPDATE shellcn_activity_lock SET v = 3 WHERE id = 1`)
		secondDone <- err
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
	var holderRows []plugin.TableRow
	for _, r := range waits.(plugin.Page[plugin.TableRow]).Items {
		if intValue(r["id"]) == holderID {
			holderRows = append(holderRows, r)
		}
	}
	if len(holderRows) != 1 {
		t.Fatalf("lock waits should list the blocker %d once, got %#v", holderID, waits)
	}
	if got := holderRows[0]; intValue(got["waiting"]) != 2 || !strings.Contains(fmt.Sprint(got["waiting_ids"]), fmt.Sprint(waiterID)) || !strings.Contains(fmt.Sprint(got["waiting_ids"]), fmt.Sprint(secondID)) {
		t.Fatalf("blocker row should aggregate both waiters %d and %d: %#v", waiterID, secondID, got)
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
	if err := <-secondDone; err != nil {
		t.Fatalf("the second waiter should proceed once the holder is killed: %v", err)
	}
	var v int
	if err := db.QueryRowContext(ctx, `SELECT v FROM shellcn_activity_lock WHERE id = 1`).Scan(&v); err != nil || v != 3 {
		t.Fatalf("killed holder's update should roll back and the waiter's apply: v=%d err=%v", v, err)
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

// TestProcesslistWithoutProcessPrivilege covers the common app account: no
// PROCESS, so INNODB_TRX is unreadable, yet MySQL still lets it see and kill
// its own threads.
func TestProcesslistWithoutProcessPrivilege(t *testing.T) {
	if os.Getenv("SHELLCN_MYSQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MYSQL_INTEGRATION=1 to run against MySQL or MariaDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := integrationConfig(ctx, t)
	rootDSN := fmt.Sprintf("%s:%s@tcp(%s:%v)/%s", cfg["username"], cfg["password"], cfg["host"], cfg["port"], cfg["database"])
	root, err := sql.Open("mysql", rootDSN)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = root.Close() })
	for _, stmt := range []string{
		`DROP USER IF EXISTS 'shellcn_lowpriv'@'%'`,
		`CREATE USER 'shellcn_lowpriv'@'%' IDENTIFIED BY 'low-pass'`,
		fmt.Sprintf("GRANT SELECT ON `%s`.* TO 'shellcn_lowpriv'@'%%'", cfg["database"]),
	} {
		if _, err := root.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	t.Cleanup(func() { _, _ = root.ExecContext(context.Background(), `DROP USER IF EXISTS 'shellcn_lowpriv'@'%'`) })

	low := map[string]any{}
	for k, v := range cfg {
		low[k] = v
	}
	low["username"], low["password"], low["read_only"] = "shellcn_lowpriv", "low-pass", false
	sess, err := connect(ctx, plugin.ConnectConfig{Config: low, Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect as lowpriv: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	s := sess.(*Session)
	call := func(h plugin.Handler, params map[string]string) (any, error) {
		return h(plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, params, nil, nil))
	}

	lowDB, err := sql.Open("mysql", fmt.Sprintf("shellcn_lowpriv:low-pass@tcp(%s:%v)/%s", cfg["host"], cfg["port"], cfg["database"]))
	if err != nil {
		t.Fatalf("open lowpriv: %v", err)
	}
	t.Cleanup(func() { _ = lowDB.Close() })
	sleeper, sleeperID := pinned(ctx, t, lowDB)
	sleepDone := make(chan error, 1)
	go func() {
		_, err := sleeper.ExecContext(ctx, `SELECT SLEEP(30)`)
		sleepDone <- err
	}()
	_, rootID := pinned(ctx, t, root)

	var mine plugin.TableRow
	deadline := time.Now().Add(10 * time.Second)
	for mine == nil {
		out, err := call(listProcesses, map[string]string{"state": "active"})
		if err != nil {
			t.Fatalf("active threads without PROCESS: %v", err)
		}
		for _, r := range out.(plugin.Page[plugin.TableRow]).Items {
			if intValue(r["id"]) == rootID {
				t.Fatalf("an account without PROCESS must not see root's thread: %#v", r)
			}
			if intValue(r["id"]) == sleeperID {
				mine = r
			}
		}
		if mine == nil {
			if time.Now().After(deadline) {
				t.Fatalf("own sleeping thread %d never listed: %#v", sleeperID, out)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if mine["trx_state"] != trxNeedsProcess || mine["trx_seconds"] != nil || mine["canKill"] != true {
		t.Fatalf("own thread row = %#v, want transaction columns marked as needing PROCESS", mine)
	}
	if _, err := call(listProcesses, nil); err != nil {
		t.Fatalf("processlist without PROCESS: %v", err)
	}
	detail, err := call(threadDetail, map[string]string{"id": fmt.Sprint(sleeperID)})
	if err != nil || intValue(detail.(plugin.TableRow)["id"]) != sleeperID {
		t.Fatalf("own thread detail = %#v, %v", detail, err)
	}
	if _, err := call(listLockWaits, nil); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("lock waits without PROCESS = %v, want the privilege error as forbidden", err)
	}
	if _, err := call(killConnection, map[string]string{"id": fmt.Sprint(rootID)}); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("killing an invisible root thread = %v, want not found", err)
	}

	if _, err := call(killConnection, map[string]string{"id": fmt.Sprint(sleeperID)}); err != nil {
		t.Fatalf("kill own connection: %v", err)
	}
	select {
	case err := <-sleepDone:
		if err == nil {
			t.Fatal("SLEEP finished normally, so KILL CONNECTION never reached it")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("KILL CONNECTION did not reach the account's own thread")
	}
	if err := sleeper.PingContext(ctx); err == nil {
		t.Fatal("own thread still connected after KILL CONNECTION")
	}
}
