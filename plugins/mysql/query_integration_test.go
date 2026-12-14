package mysql

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func connectIntegration(ctx context.Context, t *testing.T, cfg map[string]any, overrides map[string]any) *Session {
	t.Helper()
	merged := map[string]any{}
	for k, v := range cfg {
		merged[k] = v
	}
	for k, v := range overrides {
		merged[k] = v
	}
	sess, err := connect(ctx, plugin.ConnectConfig{Config: merged, Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess.(*Session)
}

func openEditor(ctx context.Context, t *testing.T, s *Session, database string) *plugintest.StreamClient {
	t.Helper()
	query := url.Values{}
	if database != "" {
		query.Set("p.database", database)
	}
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, nil, query, nil)
	return plugintest.OpenStream(t, rc, queryStream)
}

func runEditorQuery(ctx context.Context, t *testing.T, s *Session, query string) map[string]any {
	t.Helper()
	return mustRun(t, openEditor(ctx, t, s, ""), query)
}

func mustRun(t *testing.T, editor *plugintest.StreamClient, query string) map[string]any {
	t.Helper()
	frame := editor.Request(sqldb.QueryRequest{Query: query, Confirm: true})
	if frame["error"] != nil {
		t.Fatalf("query %q: %v", query, frame["error"])
	}
	return frame
}

func firstCell(frame map[string]any) any {
	return frame["rows"].([]any)[0].([]any)[0]
}

func runningQueries(ctx context.Context, t *testing.T, s *Session, marker string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE COMMAND = 'Query' AND INFO LIKE CONCAT('%', ?, '%') AND ID <> CONNECTION_ID()`, marker).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func killTarget(ctx context.Context, t *testing.T, s *Session, marker string) int64 {
	t.Helper()
	var id int64
	_ = s.db.QueryRowContext(ctx, `SELECT ID FROM information_schema.PROCESSLIST WHERE INFO LIKE CONCAT('%', ?, '%') AND ID <> CONNECTION_ID() LIMIT 1`, marker).Scan(&id)
	return id
}

func waitNotRunning(ctx context.Context, t *testing.T, s *Session, marker string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for runningQueries(ctx, t, s, marker) > 0 {
		if time.Now().After(deadline) {
			t.Fatalf("query %q is still running on the server", marker)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestMySQLQueryEditorIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_MYSQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MYSQL_INTEGRATION=1 to run against MySQL or MariaDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cfg := integrationConfig(ctx, t)
	s := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false, "require_destructive_confirmation": true, "row_limit": 50, "query_timeout": "20s"})
	suffix := fmt.Sprint(time.Now().UnixNano())
	scoped := "it_scope_" + suffix
	table := "it_edge_" + suffix
	base := fmt.Sprint(cfg["database"])
	mustRun(t, openEditor(ctx, t, s, ""), fmt.Sprintf("CREATE DATABASE `%s`; CREATE TABLE `%[1]s`.only_here (v INT); INSERT INTO `%[1]s`.only_here VALUES (42)", scoped))
	mustRun(t, openEditor(ctx, t, s, ""), fmt.Sprintf(`CREATE TABLE %s (id BIGINT UNSIGNED PRIMARY KEY, exact DECIMAL(30,10), flag TINYINT(1), raw VARBINARY(8), doc JSON, day DATE, at DATETIME, span TIME, label VARCHAR(64));
INSERT INTO %[1]s VALUES
 (18446744073709551615, 12345678901234567890.0123456789, NULL, UNHEX('DEADBEEF'), '{"n": 9007199254740993}', '2026-01-01', '2026-03-29 01:30:00', '-838:59:59', 'target'),
 (18446744073709551614, 1, 0, '', NULL, '1000-01-01', NULL, '00:00:00', 'neighbour')`, table))
	t.Cleanup(func() {
		_, _ = s.db.ExecContext(context.Background(), "DROP DATABASE IF EXISTS `"+scoped+"`")
		_, _ = s.db.ExecContext(context.Background(), "DROP TABLE IF EXISTS `"+base+"`.`"+table+"`")
	})

	t.Run("database param scopes the tab", func(t *testing.T) {
		frame := mustRun(t, openEditor(ctx, t, s, scoped), "SELECT v FROM only_here")
		if firstCell(frame) != float64(42) {
			t.Fatalf("frame = %#v", frame)
		}
	})

	t.Run("rows come from the result set, not the first keyword", func(t *testing.T) {
		editor := openEditor(ctx, t, s, "")
		queries := []string{"(SELECT 7)", "/* c */ SELECT 7"}
		var version string
		if err := s.db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.ToLower(version), "mariadb") {
			queries = append(queries, "TABLE "+table) // MySQL 8.0.19+ only
		}
		for _, q := range queries {
			if frame := mustRun(t, editor, q); len(frame["rows"].([]any)) == 0 {
				t.Fatalf("%q returned no rows: %#v", q, frame)
			}
		}
		frame := mustRun(t, editor, "UPDATE "+table+" SET label = label")
		if frame["commandTag"] != "UPDATE 0" {
			t.Fatalf("update tag = %#v", frame["commandTag"])
		}
	})

	t.Run("exact values and column types", func(t *testing.T) {
		frame := runEditorQuery(ctx, t, s, "SELECT * FROM "+table+" ORDER BY id DESC")
		rows := frame["rows"].([]any)
		row := rows[0].([]any)
		want := []any{"18446744073709551615", "12345678901234567890.0123456789", nil, "0xdeadbeef", nil, "2026-01-01", "2026-03-29 01:30:00", "-838:59:59", "target"}
		for i, w := range want {
			if w != nil && row[i] != w {
				t.Errorf("column %d = %#v, want %#v", i, row[i], w)
			}
		}
		if row[2] != nil {
			t.Errorf("NULL tinyint = %#v", row[2])
		}
		// MariaDB's JSON is LONGTEXT, so it arrives as text.
		switch doc := row[4].(type) {
		case map[string]any:
			if fmt.Sprint(doc["n"]) == "" {
				t.Errorf("json = %#v", row[4])
			}
		case string:
			if !strings.Contains(doc, "9007199254740993") {
				t.Errorf("json text = %q", doc)
			}
		default:
			t.Errorf("json = %#v", row[4])
		}
		if zero := rows[1].([]any)[5]; zero != "1000-01-01" {
			t.Errorf("early date = %#v", zero)
		}
		if types := fmt.Sprint(frame["columnTypes"]); !strings.Contains(types, "unsigned bigint") || !strings.Contains(types, "decimal") {
			t.Errorf("columnTypes = %s", types)
		}
	})

	t.Run("grid row key targets the exact unsigned bigint row", func(t *testing.T) {
		params := map[string]string{"database": base, "table": table}
		res, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		var key map[string]any
		for _, r := range res.(plugin.Page[plugin.TableRow]).Items {
			if r["label"] == "target" {
				key = r[plugin.RowKey].(map[string]any)
			}
		}
		if key["id"] != "18446744073709551615" {
			t.Fatalf("_key = %#v", key)
		}
		if _, err := updateRow(rowMutationRC(ctx, s, params, map[string]any{"key": key, "values": map[string]any{"label": "edited"}})); err != nil {
			t.Fatalf("update: %v", err)
		}
		got := fmt.Sprint(runEditorQuery(ctx, t, s, "SELECT CAST(id AS CHAR), label FROM "+table+" ORDER BY id")["rows"])
		if got != "[[18446744073709551614 neighbour] [18446744073709551615 edited]]" {
			t.Fatalf("rows after edit = %s", got)
		}
	})

	t.Run("one tab keeps one connection", func(t *testing.T) {
		editor := openEditor(ctx, t, s, "")
		id := firstCell(mustRun(t, editor, "SELECT CONNECTION_ID()"))
		mustRun(t, editor, "CREATE TEMPORARY TABLE it_tmp (a INT); INSERT INTO it_tmp VALUES (1)")
		if got := firstCell(mustRun(t, editor, "SELECT COUNT(*) FROM it_tmp")); got != float64(1) {
			t.Fatalf("temp table not visible: %v", got)
		}
		mustRun(t, editor, "START TRANSACTION; UPDATE "+table+" SET label = 'in-tx'")
		if got := fmt.Sprint(runEditorQuery(ctx, t, s, "SELECT label FROM "+table)["rows"]); strings.Contains(got, "in-tx") {
			t.Fatal("uncommitted update leaked into another tab")
		}
		mustRun(t, editor, "ROLLBACK")
		if got := fmt.Sprint(mustRun(t, editor, "SELECT label FROM "+table)["rows"]); strings.Contains(got, "in-tx") {
			t.Fatal("ROLLBACK did not undo the update")
		}
		mustRun(t, editor, "USE `"+scoped+"`")
		if got := firstCell(mustRun(t, editor, "SELECT v FROM only_here")); got != float64(42) {
			t.Fatalf("USE did not persist: %v", got)
		}
		if got := firstCell(mustRun(t, editor, "SELECT CONNECTION_ID()")); got != id {
			t.Fatalf("tab moved from connection %v to %v", id, got)
		}
	})

	t.Run("cancel kills the statement on the server", func(t *testing.T) {
		editor := openEditor(ctx, t, s, "")
		id := firstCell(mustRun(t, editor, "SELECT CONNECTION_ID()"))
		editor.Send(sqldb.QueryRequest{Query: "SELECT SLEEP(60) /* it-cancel */", RequestID: "r-cancel"})
		deadline := time.Now().Add(5 * time.Second)
		for runningQueries(ctx, t, s, "it-cancel") == 0 {
			if time.Now().After(deadline) {
				t.Fatal("query never started")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !s.requests.Cancel("r-cancel") {
			t.Fatal("request not tracked")
		}
		frame := editor.Next()
		if frame["requestId"] != "r-cancel" || !strings.Contains(fmt.Sprint(frame["error"]), "cancelled") {
			t.Fatalf("frame = %#v", frame)
		}
		waitNotRunning(ctx, t, s, "it-cancel")
		if got := firstCell(mustRun(t, editor, "SELECT CONNECTION_ID()")); got != id {
			t.Fatalf("cancel dropped the tab connection: %v -> %v", id, got)
		}
	})

	t.Run("timeout kills the statement on the server", func(t *testing.T) {
		short := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false, "query_timeout": "1s"})
		frame := openEditor(ctx, t, short, "").Request(sqldb.QueryRequest{Query: "SELECT SLEEP(60) /* it-timeout */"})
		if !strings.Contains(fmt.Sprint(frame["error"]), "timed out") {
			t.Fatalf("frame = %#v", frame)
		}
		waitNotRunning(ctx, t, s, "it-timeout")
	})

	t.Run("row limit stops the transfer", func(t *testing.T) {
		editor := openEditor(ctx, t, s, "")
		nums := "it_nums_" + suffix
		t.Cleanup(func() { _, _ = s.db.ExecContext(context.Background(), "DROP TABLE IF EXISTS `"+base+"`."+nums) })
		mustRun(t, editor, "CREATE TABLE "+nums+" (n INT); INSERT INTO "+nums+" VALUES (1)")
		for i := 0; i < 16; i++ {
			mustRun(t, editor, "INSERT INTO "+nums+" SELECT n FROM "+nums)
		}
		frame := mustRun(t, editor, "SELECT n FROM "+nums+" /* it-limit */")
		if frame["truncated"] != true || len(frame["rows"].([]any)) != 50 {
			t.Fatalf("truncated=%v rows=%d", frame["truncated"], len(frame["rows"].([]any)))
		}

		ro := connectIntegration(ctx, t, cfg, map[string]any{"read_only": true, "row_limit": 50})
		start := time.Now()
		frame = mustRun(t, openEditor(ctx, t, ro, ""), "SELECT n, SLEEP(0.002) FROM `"+base+"`."+nums+" /* it-ro-limit */")
		if frame["truncated"] != true || len(frame["rows"].([]any)) != 50 {
			t.Fatalf("read-only: truncated=%v rows=%d", frame["truncated"], len(frame["rows"].([]any)))
		}
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Fatalf("read-only row limit drained the result: %s", elapsed)
		}
		waitNotRunning(ctx, t, ro, "it-ro-limit")

		short := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false, "row_limit": 50, "query_timeout": "2s"})
		frame = openEditor(ctx, t, short, "").Request(sqldb.QueryRequest{Query: "SELECT n, SLEEP(0.001) FROM `" + base + "`." + nums + " /* it-drain-timeout */"})
		if msg := fmt.Sprint(frame["error"]); !strings.Contains(msg, "timed out") || !strings.Contains(msg, "first 50 rows") {
			t.Fatalf("drain timeout: error = %q", msg)
		}
		if statements, _ := frame["statements"].([]any); len(statements) != 1 || len(statements[0].(map[string]any)["rows"].([]any)) != 50 {
			t.Fatalf("drain timeout: statements = %#v", frame["statements"])
		}
		waitNotRunning(ctx, t, short, "it-drain-timeout")
	})

	t.Run("a procedure past the row limit runs to the end", func(t *testing.T) {
		logTable, proc := "it_proclog_"+suffix, "it_proc_"+suffix
		t.Cleanup(func() {
			_, _ = s.db.ExecContext(context.Background(), "DROP PROCEDURE IF EXISTS `"+base+"`."+proc)
			_, _ = s.db.ExecContext(context.Background(), "DROP TABLE IF EXISTS `"+base+"`."+logTable)
		})
		editor := openEditor(ctx, t, s, "")
		mustRun(t, editor, "CREATE TABLE "+logTable+" (n INT)")
		mustRun(t, editor, "CREATE PROCEDURE "+proc+"() BEGIN INSERT INTO "+logTable+" VALUES (1); SELECT a.help_topic_id, REPEAT('x', 200) FROM mysql.help_topic a, mysql.help_topic b LIMIT 200000; INSERT INTO "+logTable+" VALUES (2); END")
		if frame := mustRun(t, editor, "CALL "+proc+"()"); frame["truncated"] != true {
			t.Fatalf("frame = %#v", frame["truncated"])
		}
		if n := firstCell(mustRun(t, openEditor(ctx, t, s, ""), "SELECT COUNT(*) FROM "+logTable)); fmt.Sprint(n) != "2" {
			t.Fatalf("procedure rows written = %v, want 2", n)
		}
	})

	t.Run("a procedure shows every result set it returns", func(t *testing.T) {
		proc := "it_sets_" + suffix
		t.Cleanup(func() { _, _ = s.db.ExecContext(context.Background(), "DROP PROCEDURE IF EXISTS `"+base+"`."+proc) })
		editor := openEditor(ctx, t, s, "")
		mustRun(t, editor, "CREATE PROCEDURE "+proc+"() BEGIN SELECT 1 AS first_set; SELECT 'two' AS second_set, 2 AS n UNION ALL SELECT 'three', 3; END")
		frame := mustRun(t, editor, "CALL "+proc+"()")
		statements, _ := frame["statements"].([]any)
		if len(statements) != 1 {
			t.Fatalf("statements = %#v", frame["statements"])
		}
		first := statements[0].(map[string]any)
		more, _ := first["more"].([]any)
		if fmt.Sprint(first["columns"]) != "[first_set]" || len(more) != 1 {
			t.Fatalf("first = %#v", first)
		}
		second := more[0].(map[string]any)
		if fmt.Sprint(second["columns"]) != "[second_set n]" || fmt.Sprint(second["rows"]) != "[[two 2] [three 3]]" || fmt.Sprint(second["rowCount"]) != "2" {
			t.Fatalf("second = %#v", second)
		}
		if n := firstCell(mustRun(t, editor, "SELECT 7")); fmt.Sprint(n) != "7" {
			t.Fatalf("the connection is not usable after the call: %v", n)
		}
	})

	t.Run("a procedure that swallows KILL QUERY still ends within its timeout and the grace", func(t *testing.T) {
		procs := map[string]string{
			"it_hand_" + suffix:   "BEGIN DECLARE CONTINUE HANDLER FOR SQLEXCEPTION BEGIN END; WHILE 1 DO SELECT 1 AS n; DO SLEEP(0.001); END WHILE; END",
			"it_hsleep_" + suffix: "BEGIN DECLARE CONTINUE HANDLER FOR SQLEXCEPTION BEGIN END; WHILE 1 DO SELECT SLEEP(0.2) AS n; END WHILE; END",
		}
		setup := openEditor(ctx, t, s, "")
		for name, body := range procs {
			mustRun(t, setup, "CREATE PROCEDURE "+name+"() "+body)
			t.Cleanup(func() { _, _ = s.db.ExecContext(context.Background(), "DROP PROCEDURE IF EXISTS `"+base+"`."+name) })
		}
		ends := func(t *testing.T, sess *Session, editor *plugintest.StreamClient, name, want string, cancelAfter, within time.Duration) {
			t.Helper()
			editor.Send(sqldb.QueryRequest{Query: "CALL " + name + "()", RequestID: name, Confirm: true})
			if cancelAfter > 0 {
				time.Sleep(cancelAfter)
				sess.requests.Cancel(name)
			}
			answered := make(chan map[string]any, 1)
			go func() {
				frame := editor.Next()
				for frame["requestId"] != name {
					frame = editor.Next()
				}
				answered <- frame
			}()
			var frame map[string]any
			select {
			case frame = <-answered:
			case <-time.After(within):
				_, _ = s.db.ExecContext(context.Background(), "KILL "+strconv.FormatInt(killTarget(ctx, t, s, "CALL "+name), 10))
				t.Fatalf("CALL %s is still running %s after it started", name, within)
			}
			if !strings.Contains(fmt.Sprint(frame["error"]), want) {
				t.Fatalf("CALL %s answered %#v, want %q", name, frame, want)
			}
			waitNotRunning(ctx, t, s, "CALL "+name)
			if n := firstCell(mustRun(t, editor, "SELECT 7")); fmt.Sprint(n) != "7" {
				t.Fatalf("the console does not run after the kill: %v", n)
			}
		}
		timed := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false, "query_timeout": "3s"})
		for name := range procs {
			ends(t, timed, openEditor(ctx, t, timed, base), name, "timed out", 0, 3*time.Second+cancelGracePeriod+3*time.Second)
		}
		patient := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false, "query_timeout": "60s"})
		for name := range procs {
			ends(t, patient, openEditor(ctx, t, patient, base), name, "cancelled", time.Second, time.Second+cancelGracePeriod+3*time.Second)
		}
	})

	t.Run("a procedure keeps a bounded number of result sets and rows", func(t *testing.T) {
		many, wide := "it_many_"+suffix, "it_wide_"+suffix
		t.Cleanup(func() {
			_, _ = s.db.ExecContext(context.Background(), "DROP PROCEDURE IF EXISTS `"+base+"`."+many)
			_, _ = s.db.ExecContext(context.Background(), "DROP PROCEDURE IF EXISTS `"+base+"`."+wide)
		})
		editor := openEditor(ctx, t, s, "")
		mustRun(t, editor, "CREATE PROCEDURE "+many+"() BEGIN DECLARE i INT DEFAULT 0; WHILE i < 30 DO SELECT i AS n; SET i = i + 1; END WHILE; END")
		first := mustRun(t, editor, "CALL "+many+"()")["statements"].([]any)[0].(map[string]any)
		if more := first["more"].([]any); len(more) != sqldb.MaxResultSets-1 || fmt.Sprint(first["omittedSets"]) != "10" {
			t.Fatalf("kept %d sets, omitted %v; want %d and 10", len(more)+1, first["omittedSets"], sqldb.MaxResultSets)
		}
		if n := firstCell(mustRun(t, editor, "SELECT 7")); fmt.Sprint(n) != "7" {
			t.Fatalf("the connection is not usable after the call: %v", n)
		}

		big := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false, "row_limit": 1000, "query_timeout": "20s"})
		editor = openEditor(ctx, t, big, "")
		mustRun(t, editor, "CREATE PROCEDURE "+wide+"() BEGIN DECLARE i INT DEFAULT 0; WHILE i < 100 DO WITH RECURSIVE s (n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM s WHERE n < 1000) SELECT REPEAT('x', 200) AS pad, n FROM s; SET i = i + 1; END WHILE; END")
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		frame := mustRun(t, editor, "CALL "+wide+"()")
		runtime.ReadMemStats(&after)
		raw, _ := json.Marshal(frame)
		head := frame["statements"].([]any)[0].(map[string]any)
		if len(head["rows"].([]any)) != 1000 || head["more"] != nil || fmt.Sprint(head["omittedSets"]) != "99" {
			t.Fatalf("rows %d, more %v, omitted %v", len(head["rows"].([]any)), head["more"] != nil, head["omittedSets"])
		}
		if len(raw) > 1<<20 {
			t.Fatalf("the answer is %d bytes; the row limit holds across result sets", len(raw))
		}
		if grew := after.TotalAlloc - before.TotalAlloc; grew > 64<<20 {
			t.Fatalf("the call allocated %d MiB; discarded result sets must not be kept", grew>>20)
		}
	})

	t.Run("read-only mode blocks disguised writes", func(t *testing.T) {
		ro := connectIntegration(ctx, t, cfg, map[string]any{"read_only": true})
		for _, q := range []string{"SELECT * FROM " + table + " INTO OUTFILE '/tmp/x'", "/*!50000 DELETE FROM " + table + " */"} {
			frame := openEditor(ctx, t, ro, "").Request(sqldb.QueryRequest{Query: q})
			if !strings.Contains(fmt.Sprint(frame["error"]), "read-only") {
				t.Fatalf("%q: frame = %#v", q, frame)
			}
		}
		conn, err := ro.openQueryConn(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		if _, err := conn.Run(ctx, "DELETE FROM `"+base+"`.`"+table+"`", 10); err == nil {
			t.Fatal("server accepted a write in read-only mode")
		}
	})

	t.Run("frames report an open transaction", func(t *testing.T) {
		editor := openEditor(ctx, t, s, "")
		if frame := mustRun(t, editor, "BEGIN; SELECT 1"); frame["inTransaction"] != true {
			t.Fatalf("after BEGIN: %#v", frame)
		}
		if frame := mustRun(t, editor, "SELECT 2"); frame["inTransaction"] != true {
			t.Fatalf("inside the transaction: %#v", frame)
		}
		if frame := mustRun(t, editor, "ROLLBACK"); frame["inTransaction"] != nil {
			t.Fatalf("after ROLLBACK: %#v", frame)
		}
	})

	t.Run("transactions opened without BEGIN are reported", func(t *testing.T) {
		editor := openEditor(ctx, t, s, "")
		expect := func(query string, want bool) {
			t.Helper()
			if frame := mustRun(t, editor, query); (frame["inTransaction"] == true) != want {
				t.Fatalf("after %q: inTransaction = %v, want %v", query, frame["inTransaction"], want)
			}
		}
		expect("SET autocommit = 0", false)
		expect("SELECT COUNT(*) FROM "+table, true)
		expect("COMMIT", false)
		expect("SELECT 1", true)
		expect("SET autocommit = 1", false)
		expect("SELECT 1", false)
		xa, prepared := "'it_xa_"+suffix+"'", "'it_xa_prep_"+suffix+"'"
		// A prepared XA transaction outlives its session, so a failed run must
		// not leave it behind for the next one.
		t.Cleanup(func() {
			_, _ = s.db.ExecContext(context.Background(), "XA ROLLBACK "+xa)
			_, _ = s.db.ExecContext(context.Background(), "XA ROLLBACK "+prepared)
		})
		expect("XA START "+xa, true)
		expect("XA END "+xa, true)
		expect("XA ROLLBACK "+xa, false)
		expect("XA START "+prepared, true)
		expect("XA END "+prepared, true)
		if frame := mustRun(t, editor, "XA PREPARE "+prepared); frame["inTransaction"] != true || frame["transactionPrepared"] != true {
			t.Fatalf("after XA PREPARE: %#v", frame)
		}
		if frame := mustRun(t, editor, "XA ROLLBACK "+prepared); frame["transactionPrepared"] != nil {
			t.Fatalf("after XA ROLLBACK: %#v", frame)
		}
	})

	t.Run("a deadlock clears the open transaction", func(t *testing.T) {
		first, second := openEditor(ctx, t, s, ""), openEditor(ctx, t, s, "")
		ids := []string{"18446744073709551615", "18446744073709551614"}
		mustRun(t, first, "BEGIN; UPDATE "+table+" SET label = label WHERE id = "+ids[0])
		mustRun(t, second, "BEGIN; UPDATE "+table+" SET label = label WHERE id = "+ids[1])
		first.Send(sqldb.QueryRequest{Query: "UPDATE " + table + " SET label = label WHERE id = " + ids[1], RequestID: "wait", Confirm: true})
		time.Sleep(300 * time.Millisecond)
		victim := second.Request(sqldb.QueryRequest{Query: "UPDATE " + table + " SET label = label WHERE id = " + ids[0], Confirm: true})
		waiter := first.Next()
		if victim["error"] == nil {
			victim, waiter = waiter, victim
		}
		if victim["error"] == nil || !strings.Contains(fmt.Sprint(victim["error"]), "eadlock") {
			t.Fatalf("no deadlock: %v / %v", victim["error"], waiter["error"])
		}
		if victim["inTransaction"] == true {
			t.Fatalf("the deadlock rolled the transaction back but it is still reported open: %#v", victim)
		}
		_ = first.Request(sqldb.QueryRequest{Query: "ROLLBACK"})
		_ = second.Request(sqldb.QueryRequest{Query: "ROLLBACK"})
	})

	t.Run("closing the session closes the editor connection", func(t *testing.T) {
		closing := connectIntegration(ctx, t, cfg, nil)
		id := firstCell(mustRun(t, openEditor(ctx, t, closing, ""), "SELECT CONNECTION_ID()"))
		if err := closing.Close(); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			var n int
			if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE ID = ?", fmt.Sprint(id)).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("editor connection %v outlived its session", id)
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
}
