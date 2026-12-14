package postgresql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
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

func openEditor(ctx context.Context, t *testing.T, s *Session) *plugintest.StreamClient {
	t.Helper()
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, nil, nil, nil)
	return plugintest.OpenStream(t, rc, queryStream)
}

func runEditorQuery(ctx context.Context, t *testing.T, s *Session, requestID, query string) map[string]any {
	t.Helper()
	frame := openEditor(ctx, t, s).Request(sqldb.QueryRequest{Query: query, RequestID: requestID, Confirm: true})
	if frame["error"] != nil {
		t.Fatalf("query %q: %v", query, frame["error"])
	}
	return frame
}

func mustRun(t *testing.T, editor *plugintest.StreamClient, query string) map[string]any {
	t.Helper()
	frame := editor.Request(sqldb.QueryRequest{Query: query, Confirm: true})
	if frame["error"] != nil {
		t.Fatalf("query %q: %v", query, frame["error"])
	}
	return frame
}

// jsonCell is a JSON document cell as it arrives over the wire.
func jsonCell(text string) map[string]any {
	return map[string]any{plugin.JSONTextKey: text}
}

func gridPage(ctx context.Context, t *testing.T, s *Session, params map[string]string, q url.Values) []map[string]any {
	t.Helper()
	res, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, params, q, nil))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(res)
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	return page.Items
}

func gridIDs(ctx context.Context, t *testing.T, s *Session, params map[string]string, q url.Values) []int {
	var ids []int
	for _, row := range gridPage(ctx, t, s, params, q) {
		ids = append(ids, int(row["id"].(float64)))
	}
	return ids
}

func gridCells(ctx context.Context, t *testing.T, s *Session, params map[string]string, q url.Values, col string) []any {
	var out []any
	for _, row := range gridPage(ctx, t, s, params, q) {
		if text, ok := plugin.AsJSONText(row[col]); ok {
			out = append(out, plugin.JSONText(text))
		} else {
			out = append(out, row[col])
		}
	}
	return out
}

func firstCell(frame map[string]any) any {
	return frame["rows"].([]any)[0].([]any)[0]
}

func activeQueries(ctx context.Context, t *testing.T, s *Session, marker string) int {
	t.Helper()
	pool, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE state = 'active' AND query LIKE '%' || $1 || '%' AND pid <> pg_backend_pid()`, marker).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func waitNoActive(ctx context.Context, t *testing.T, s *Session, marker string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for activeQueries(ctx, t, s, marker) > 0 {
		if time.Now().After(deadline) {
			t.Fatalf("query %q is still running on the server", marker)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestPostgreSQLQueryEditorIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cfg := integrationConfig(ctx, t)
	s := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false, "require_destructive_confirmation": true, "row_limit": 50, "query_timeout": "20s"})
	suffix := fmt.Sprint(time.Now().UnixNano())
	table := "it_edge_" + suffix
	mustRun(t, openEditor(ctx, t, s), fmt.Sprintf(`CREATE TABLE public.%s (id bigint PRIMARY KEY, exact numeric(30,10), span interval, pt point, uid uuid, day date, at timestamptz, flag boolean, doc jsonb, label text);
INSERT INTO public.%[1]s VALUES
 (9007199254740993, 12345678901234567890.0123456789, '1 day 02:03:04', '(1.5,-2.25)', 'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', '2026-01-01', '2026-03-29 01:30:00+00', NULL, '{"n": 9007199254740993}', 'target'),
 (9007199254740992, 1, '0', '(0,0)', NULL, 'infinity', NULL, false, NULL, 'neighbour');`, table))
	t.Cleanup(func() {
		pool, _ := s.poolFor(context.Background(), "")
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS public."+table)
	})

	t.Run("exact values and column types", func(t *testing.T) {
		frame := runEditorQuery(ctx, t, s, "", "SELECT * FROM public."+table+" ORDER BY id DESC")
		row := frame["rows"].([]any)[0].([]any)
		want := []any{"9007199254740993", "12345678901234567890.0123456789", "1 day 02:03:04", "(1.5,-2.25)", "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11", "2026-01-01", nil, nil, nil, "target"}
		for i, w := range want {
			if w != nil && row[i] != w {
				t.Errorf("column %d = %#v, want %#v", i, row[i], w)
			}
		}
		if row[7] != nil {
			t.Errorf("NULL boolean = %#v, want null", row[7])
		}
		if at, _ := row[6].(string); !strings.HasPrefix(at, "2026-03-29 01:30:00") || !strings.Contains(at, "+") {
			t.Errorf("timestamptz = %#v, want server text with offset", row[6])
		}
		types := fmt.Sprint(frame["columnTypes"])
		for _, typ := range []string{"int8", "numeric", "interval", "point", "uuid", "date", "timestamptz", "bool", "jsonb", "text"} {
			if !strings.Contains(types, typ) {
				t.Errorf("columnTypes %s missing %s", types, typ)
			}
		}
	})

	t.Run("json documents keep their exact text", func(t *testing.T) {
		docs := "it_json_" + suffix
		doc := `{"big": 9223372036854775809, "huge": 1e400, "n": null, "list": [null, {"x": null}]}`
		mustRun(t, openEditor(ctx, t, s), fmt.Sprintf(`CREATE TABLE public.%s (id int PRIMARY KEY, j json, jb jsonb);
INSERT INTO public.%[1]s VALUES (1, '%s', '%[2]s'), (2, 'null', 'null'), (3, NULL, NULL);`, docs, doc))
		t.Cleanup(func() {
			pool, _ := s.poolFor(context.Background(), "")
			_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS public."+docs)
		})
		server := runEditorQuery(ctx, t, s, "", "SELECT j::text, jb::text FROM public."+docs+" WHERE id = 1")["rows"].([]any)[0].([]any)
		want := map[int][2]any{
			1: {jsonCell(server[0].(string)), jsonCell(server[1].(string))},
			2: {jsonCell("null"), jsonCell("null")},
			3: {nil, nil},
		}
		if server[0] != doc {
			t.Fatalf("json text = %q, want it as written", server[0])
		}

		frame := runEditorQuery(ctx, t, s, "", "SELECT id, j, jb FROM public."+docs+" ORDER BY id")
		for _, r := range frame["rows"].([]any) {
			row := r.([]any)
			w := want[int(row[0].(float64))]
			if fmt.Sprint(row[1:]) != fmt.Sprint(w[:]) {
				t.Errorf("console row %v = %#v, want %#v", row[0], row[1:], w)
			}
		}

		params := map[string]string{"schema": "public", "table": docs}
		res, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		grid, _ := json.Marshal(res)
		var page struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(grid, &page); err != nil {
			t.Fatal(err)
		}
		for _, row := range page.Items {
			w := want[int(row["id"].(float64))]
			if fmt.Sprint(row["j"], row["jb"]) != fmt.Sprint(w[0], w[1]) {
				t.Errorf("grid row %v = %#v %#v, want %#v", row["id"], row["j"], row["jb"], w)
			}
		}

		key := map[string]any{"id": 1}
		same := map[string]any{"j": jsonCell(doc), "jb": want[1][1]}
		if _, err := updateRow(rowMutationRC(ctx, s, params, map[string]any{"key": key, "values": same})); err != nil {
			t.Fatalf("unchanged save: %v", err)
		}
		again := runEditorQuery(ctx, t, s, "", "SELECT j::text, jb::text FROM public."+docs+" WHERE id = 1")["rows"].([]any)[0].([]any)
		if fmt.Sprint(again) != fmt.Sprint(server) {
			t.Fatalf("an unchanged save rewrote the documents: %v, was %v", again, server)
		}

		edited := map[string]any{"jb": jsonCell(`{"big": 9223372036854775811, "n": null}`)}
		if _, err := updateRow(rowMutationRC(ctx, s, params, map[string]any{"key": key, "values": edited})); err != nil {
			t.Fatalf("edit: %v", err)
		}
		got := runEditorQuery(ctx, t, s, "", "SELECT jb->>'big', jb->'n' IS NOT NULL, jsonb_typeof(jb->'n') FROM public."+docs+" WHERE id = 1")["rows"].([]any)[0]
		if fmt.Sprint(got) != "[9223372036854775811 true null]" {
			t.Fatalf("edited document = %v", got)
		}

		bad := map[string]any{"jb": jsonCell("{oops")}
		if _, err := updateRow(rowMutationRC(ctx, s, params, map[string]any{"key": key, "values": bad})); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("invalid JSON text must be refused before the database, got %v", err)
		}

		mustRun(t, openEditor(ctx, t, s), fmt.Sprintf(`INSERT INTO public.%s VALUES (4, '{"a": 1}', '{"a": 1}'), (5, '{"a":0}', '{"a":0}'), (6, '{"A": 2}', '{"A": 2}'), (7, '9', '9'), (8, '10', '10'), (9, '100', '100'), (10, '"Abc"', '"Abc"'), (11, 'true', 'true'), (12, 'null', 'null');`, docs))
		for _, col := range []string{"j", "jb"} {
			ids := gridIDs(ctx, t, s, params, url.Values{"where." + col: {`eq:{"a":1}`}})
			if fmt.Sprint(ids) != "[4]" {
				t.Errorf("filter %s = {\"a\":1} matched ids %v, want row 4", col, ids)
			}
			cells := gridCells(ctx, t, s, params, url.Values{"sort": {col}, "where.id": {"gte:4"}}, col)
			sorted := slices.Clone(cells)
			slices.SortStableFunc(sorted, plugin.CompareCells)
			if len(cells) != 9 || fmt.Sprint(cells) != fmt.Sprint(sorted) {
				t.Errorf("server sort on %s = %q, in-memory sort = %q", col, cells, sorted)
			}
			desc := gridCells(ctx, t, s, params, url.Values{"sort": {"-" + col}, "where.id": {"gte:4"}}, col)
			slices.Reverse(sorted)
			if fmt.Sprint(desc) != fmt.Sprint(sorted) {
				t.Errorf("server descending sort = %q, in-memory = %q", desc, sorted)
			}
		}
	})

	t.Run("grid row key targets the exact bigint row", func(t *testing.T) {
		params := map[string]string{"schema": "public", "table": table}
		res, err := tableRows(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		var key map[string]any
		for _, r := range res.(plugin.Page[plugin.TableRow]).Items {
			if r["label"] == "target" {
				key = r[plugin.RowKey].(map[string]any)
				if r["day"] != "2026-01-01" || r["exact"] != "12345678901234567890.0123456789" {
					t.Fatalf("grid values are not exact: %#v", r)
				}
			}
		}
		if key["id"] != "9007199254740993" {
			t.Fatalf("_key = %#v, want exact string id", key)
		}
		if _, err := updateRow(rowMutationRC(ctx, s, params, map[string]any{"key": key, "values": map[string]any{"label": "edited", "exact": "0.0000000001"}})); err != nil {
			t.Fatalf("update: %v", err)
		}
		frame := runEditorQuery(ctx, t, s, "", "SELECT id::text, label, exact::text FROM public."+table+" ORDER BY id")
		rows := fmt.Sprint(frame["rows"])
		if rows != "[[9007199254740992 neighbour 1.0000000000] [9007199254740993 edited 0.0000000001]]" {
			t.Fatalf("rows after edit = %s", rows)
		}
		if _, err := deleteRow(rowMutationRC(ctx, s, params, map[string]any{"key": key})); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if got := fmt.Sprint(runEditorQuery(ctx, t, s, "", "SELECT id::text FROM public."+table)["rows"]); got != "[[9007199254740992]]" {
			t.Fatalf("rows after delete = %s", got)
		}
	})

	t.Run("one tab keeps one connection", func(t *testing.T) {
		editor := openEditor(ctx, t, s)
		pid := firstCell(mustRun(t, editor, "SELECT pg_backend_pid()"))
		mustRun(t, editor, "CREATE TEMP TABLE it_tmp(a int); INSERT INTO it_tmp VALUES (1)")
		if got := firstCell(mustRun(t, editor, "SELECT count(*) FROM it_tmp")); got != float64(1) {
			t.Fatalf("temp table not visible on the same tab: %v", got)
		}
		mustRun(t, editor, "SET application_name = 'tab-a'")
		if got := firstCell(mustRun(t, editor, "SHOW application_name")); got != "tab-a" {
			t.Fatalf("SET did not persist: %v", got)
		}
		mustRun(t, editor, "BEGIN; UPDATE public."+table+" SET label = 'in-tx'")
		if got := firstCell(runEditorQuery(ctx, t, s, "", "SELECT label FROM public."+table+" LIMIT 1")); got == "in-tx" {
			t.Fatal("uncommitted update leaked to another tab")
		}
		mustRun(t, editor, "ROLLBACK")
		if got := firstCell(mustRun(t, editor, "SELECT label FROM public."+table+" LIMIT 1")); got == "in-tx" {
			t.Fatal("ROLLBACK did not undo the update")
		}
		if got := firstCell(mustRun(t, editor, "SELECT pg_backend_pid()")); got != pid {
			t.Fatalf("tab moved from backend %v to %v", pid, got)
		}
		other := openEditor(ctx, t, s)
		if got := firstCell(mustRun(t, other, "SHOW application_name")); got == "tab-a" {
			t.Fatal("session setting leaked into another tab")
		}
	})

	t.Run("cancel stops the statement on the server", func(t *testing.T) {
		editor := openEditor(ctx, t, s)
		pid := firstCell(mustRun(t, editor, "SELECT pg_backend_pid()"))
		editor.Send(sqldb.QueryRequest{Query: "SELECT pg_sleep(60) /* it-cancel */", RequestID: "r-cancel"})
		deadline := time.Now().Add(5 * time.Second)
		for activeQueries(ctx, t, s, "it-cancel") == 0 {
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
		waitNoActive(ctx, t, s, "it-cancel")
		if got := firstCell(mustRun(t, editor, "SELECT pg_backend_pid()")); got != pid {
			t.Fatalf("cancel dropped the tab connection: %v -> %v", pid, got)
		}
	})

	t.Run("timeout stops the statement on the server", func(t *testing.T) {
		short := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false, "query_timeout": "1s"})
		frame := openEditor(ctx, t, short).Request(sqldb.QueryRequest{Query: "SELECT pg_sleep(60) /* it-timeout */"})
		if !strings.Contains(fmt.Sprint(frame["error"]), "timed out") {
			t.Fatalf("frame = %#v", frame)
		}
		waitNoActive(ctx, t, s, "it-timeout")
	})

	t.Run("row limit caps the rows sent", func(t *testing.T) {
		frame := runEditorQuery(ctx, t, s, "", "SELECT g, repeat('x', 2000) FROM generate_series(1, 20000) g /* it-limit */")
		if frame["truncated"] != true || len(frame["rows"].([]any)) != 50 || frame["rowLimit"] != float64(50) {
			t.Fatalf("truncated=%v rows=%d rowLimit=%v", frame["truncated"], len(frame["rows"].([]any)), frame["rowLimit"])
		}
		waitNoActive(ctx, t, s, "it-limit")
	})

	t.Run("read-only mode is enforced by the server too", func(t *testing.T) {
		ro := connectIntegration(ctx, t, cfg, map[string]any{"read_only": true})
		frame := openEditor(ctx, t, ro).Request(sqldb.QueryRequest{Query: "WITH d AS (DELETE FROM public." + table + " RETURNING *) SELECT * FROM d"})
		if !strings.Contains(fmt.Sprint(frame["error"]), "read-only") {
			t.Fatalf("frame = %#v", frame)
		}
		conn, err := ro.openQueryConn(ctx, "", "")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		if _, err := conn.Run(ctx, "DELETE FROM public."+table, 10); err == nil || !strings.Contains(err.Error(), "read-only transaction") {
			t.Fatalf("server accepted a write in read-only mode: %v", err)
		}
	})

	t.Run("a console schema keeps $user and public on the search path", func(t *testing.T) {
		for schema, want := range map[string]string{
			"public":     `"$user", public`,
			"Mixed Case": `"$user", "Mixed Case", public`,
		} {
			conn, err := s.openQueryConn(ctx, "", schema)
			if err != nil {
				t.Fatal(err)
			}
			res, err := conn.Run(ctx, "SHOW search_path", 10)
			_ = conn.Close()
			if err != nil || len(res.Rows) != 1 || fmt.Sprint(res.Rows[0][0]) != want {
				t.Fatalf("%s: search_path = %+v, %v; want %s", schema, res.Rows, err, want)
			}
		}
	})

	t.Run("read-only mode cannot be switched off from inside the session", func(t *testing.T) {
		flip, purge := "it_flip_"+suffix, "it_purge_"+suffix
		mustRun(t, openEditor(ctx, t, s), fmt.Sprintf(`CREATE FUNCTION public.%s() RETURNS text LANGUAGE sql AS $$ SELECT set_config('default_transaction_read_only', 'off', false) $$;
CREATE FUNCTION public.%s() RETURNS bigint LANGUAGE sql AS $$ WITH d AS (DELETE FROM public.%s RETURNING 1) SELECT count(*) FROM d $$;`, flip, purge, table))
		t.Cleanup(func() {
			pool, _ := s.poolFor(context.Background(), "")
			_, _ = pool.Exec(context.Background(), fmt.Sprintf("DROP FUNCTION IF EXISTS public.%s(); DROP FUNCTION IF EXISTS public.%s()", flip, purge))
		})
		before := fmt.Sprint(firstCell(mustRun(t, openEditor(ctx, t, s), "SELECT count(*) FROM public."+table)))
		ro := connectIntegration(ctx, t, cfg, map[string]any{"read_only": true})
		editor := openEditor(ctx, t, ro)
		for _, quoted := range []string{
			`SELECT "set_config"('default_transaction_read_only', 'off', false)`,
			`SELECT pg_catalog."pg_terminate_backend"(0)`,
			`SELECT query_to_xml('SELECT pg_terminate_backend(0)', true, true, '')`,
			`SELECT * FROM ts_stat('SELECT to_tsvector(pg_stat_reset()::text)')`,
		} {
			if frame := editor.Request(sqldb.QueryRequest{Query: quoted}); !strings.Contains(fmt.Sprint(frame["error"]), "read-only") {
				t.Fatalf("%s: frame = %#v", quoted, frame)
			}
		}
		editor.Request(sqldb.QueryRequest{Query: "SELECT public." + flip + "()"})
		frame := editor.Request(sqldb.QueryRequest{Query: "SELECT public." + purge + "()"})
		if !strings.Contains(fmt.Sprint(frame["error"]), "read-only transaction") {
			t.Fatalf("a function wrote after flipping the session default: %#v", frame)
		}
		if frame := editor.Request(sqldb.QueryRequest{Query: "BEGIN"}); !strings.Contains(fmt.Sprint(frame["error"]), "transaction control") {
			t.Fatalf("BEGIN in read-only mode: %#v", frame)
		}
		if n := firstCell(mustRun(t, openEditor(ctx, t, s), "SELECT count(*) FROM public."+table)); fmt.Sprint(n) != before {
			t.Fatalf("rows left = %v, want %s", n, before)
		}
	})

	t.Run("read-only statements leave no advisory lock behind", func(t *testing.T) {
		lock := "it_lock_" + suffix
		mustRun(t, openEditor(ctx, t, s), fmt.Sprintf("CREATE FUNCTION public.%s() RETURNS void LANGUAGE sql AS $$ SELECT pg_advisory_lock(918273) $$", lock))
		t.Cleanup(func() {
			pool, _ := s.poolFor(context.Background(), "")
			_, _ = pool.Exec(context.Background(), fmt.Sprintf("DROP FUNCTION IF EXISTS public.%s()", lock))
		})
		ro := connectIntegration(ctx, t, cfg, map[string]any{"read_only": true})
		editor := openEditor(ctx, t, ro)
		for _, q := range []string{`SELECT U&"!0070g_advisory_lock" UESCAPE '!' (918273)`, `SELECT pg_try_advisory_lock(918273)`} {
			if frame := editor.Request(sqldb.QueryRequest{Query: q}); frame["error"] == nil {
				t.Fatalf("%s ran in read-only mode", q)
			}
		}
		mustRun(t, editor, fmt.Sprintf("SELECT public.%s()", lock))
		held := firstCell(mustRun(t, openEditor(ctx, t, s), "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND objid = 918273"))
		if fmt.Sprint(held) != "0" {
			t.Fatalf("%v advisory locks still held after the read-only statement", held)
		}
	})

	t.Run("the row limit stops a slow read in read-only mode", func(t *testing.T) {
		ro := connectIntegration(ctx, t, cfg, map[string]any{"read_only": true, "row_limit": 50, "query_timeout": "8s"})
		started := time.Now()
		frame := openEditor(ctx, t, ro).Request(sqldb.QueryRequest{Query: "SELECT g, repeat('x', 2000), pg_sleep(0.01) FROM generate_series(1, 100000) g"})
		if frame["error"] != nil || frame["truncated"] != true || len(frame["rows"].([]any)) != 50 {
			t.Fatalf("frame = %v", frame["error"])
		}
		if elapsed := time.Since(started); elapsed > 4*time.Second {
			t.Fatalf("read-only limit took %s: the rest of the result was drained", elapsed)
		}
	})

	t.Run("a drain stopped by the timeout keeps the first rows", func(t *testing.T) {
		short := connectIntegration(ctx, t, cfg, map[string]any{"read_only": false, "row_limit": 50, "query_timeout": "2s"})
		frame := openEditor(ctx, t, short).Request(sqldb.QueryRequest{Query: "SELECT g, pg_sleep(0.0005) FROM generate_series(1, 1000000) g /* it-drain-timeout */"})
		msg := fmt.Sprint(frame["error"])
		if !strings.Contains(msg, "timed out") || !strings.Contains(msg, "first 50 rows") {
			t.Fatalf("error = %q", msg)
		}
		statements, _ := frame["statements"].([]any)
		if len(statements) != 1 || len(statements[0].(map[string]any)["rows"].([]any)) != 50 {
			t.Fatalf("statements = %d", len(statements))
		}
		waitNoActive(ctx, t, s, "it-drain-timeout")
	})

	t.Run("writes by a function past the row limit are kept", func(t *testing.T) {
		logTable, fn := "it_fnlog_"+suffix, "it_fnwrite_"+suffix
		mustRun(t, openEditor(ctx, t, s), fmt.Sprintf(`CREATE TABLE public.%s (n int);
CREATE FUNCTION public.%s() RETURNS SETOF int LANGUAGE plpgsql AS $$ BEGIN INSERT INTO public.%[1]s SELECT g FROM generate_series(1, 500) g; RETURN QUERY SELECT g FROM generate_series(1, 20000) g; END $$;`, logTable, fn))
		t.Cleanup(func() {
			pool, _ := s.poolFor(context.Background(), "")
			_, _ = pool.Exec(context.Background(), fmt.Sprintf("DROP FUNCTION IF EXISTS public.%s(); DROP TABLE IF EXISTS public.%s", fn, logTable))
		})
		count := func() string {
			return fmt.Sprint(firstCell(mustRun(t, openEditor(ctx, t, s), "SELECT count(*) FROM public."+logTable)))
		}
		if frame := mustRun(t, openEditor(ctx, t, s), "SELECT * FROM public."+fn+"()"); frame["truncated"] != true {
			t.Fatalf("frame = %#v", frame["truncated"])
		}
		if n := count(); n != "500" {
			t.Fatalf("autocommit: rows written by the function = %s, want 500", n)
		}
		mustRun(t, openEditor(ctx, t, s), "TRUNCATE public."+logTable)
		editor := openEditor(ctx, t, s)
		mustRun(t, editor, "BEGIN")
		mustRun(t, editor, "SELECT * FROM public."+fn+"()")
		mustRun(t, editor, "COMMIT")
		if n := count(); n != "500" {
			t.Fatalf("in a transaction: rows written by the function = %s, want 500", n)
		}
	})

	t.Run("row locks taken past the row limit are kept", func(t *testing.T) {
		locked := "it_share_" + suffix
		mustRun(t, openEditor(ctx, t, s), fmt.Sprintf("CREATE TABLE public.%s AS SELECT g FROM generate_series(1, 200) g", locked))
		t.Cleanup(func() {
			pool, _ := s.poolFor(context.Background(), "")
			_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS public."+locked)
		})
		editor := openEditor(ctx, t, s)
		mustRun(t, editor, "BEGIN")
		mustRun(t, editor, "SELECT * FROM public."+locked+" FOR SHARE")
		other := openEditor(ctx, t, s)
		mustRun(t, other, "SET lock_timeout = '500ms'")
		frame := other.Request(sqldb.QueryRequest{Query: "UPDATE public." + locked + " SET g = g WHERE g = 150", Confirm: true})
		mustRun(t, editor, "ROLLBACK")
		if !strings.Contains(fmt.Sprint(frame["error"]), "lock") {
			t.Fatalf("a row selected FOR SHARE past the limit was not locked: %#v", frame["error"])
		}
	})

	t.Run("a read in a transaction pages through a cursor", func(t *testing.T) {
		editor := openEditor(ctx, t, s)
		mustRun(t, editor, "CREATE TEMP TABLE pages AS SELECT g FROM generate_series(1, 10000) g")
		lastResult := func(frame map[string]any) map[string]any {
			statements, _ := frame["statements"].([]any)
			if len(statements) == 0 {
				t.Fatalf("frame = %#v", frame)
			}
			return statements[len(statements)-1].(map[string]any)
		}
		mustRun(t, editor, "BEGIN")
		// Drained, these hundred million rows would run into the 20s timeout.
		frame := mustRun(t, editor, "SELECT a.g FROM pages a, pages b")
		first := lastResult(frame)
		cursor, _ := first["cursor"].(string)
		if first["truncated"] != true || cursor == "" || len(first["rows"].([]any)) != 50 || frame["inTransaction"] != true {
			t.Fatalf("first page = %#v (inTransaction %v)", first, frame["inTransaction"])
		}
		next := lastResult(editor.Request(sqldb.QueryRequest{FetchMore: cursor}))
		if rows := next["rows"].([]any); len(rows) != 50 || next["cursor"] != cursor {
			t.Fatalf("second page = %#v", next)
		}
		started := time.Now()
		mustRun(t, editor, "ROLLBACK")
		if took := time.Since(started); took > 5*time.Second {
			t.Fatalf("ROLLBACK ran the rest of the read first (%s)", took)
		}

		mustRun(t, editor, "BEGIN")
		defer mustRun(t, editor, "ROLLBACK")
		cursor = lastResult(mustRun(t, editor, "SELECT g FROM pages ORDER BY g"))["cursor"].(string)
		stale := editor.Request(sqldb.QueryRequest{FetchMore: "not-this-cursor"})
		if !strings.Contains(fmt.Sprint(stale["error"]), "no longer available") || stale["inTransaction"] != true {
			t.Fatalf("a stale cursor id answered %#v", stale)
		}
		if again := lastResult(editor.Request(sqldb.QueryRequest{FetchMore: cursor})); len(again["rows"].([]any)) != 50 {
			t.Fatalf("the open cursor after a stale id = %#v", again)
		}
		if n := firstCell(mustRun(t, editor, "SELECT 43")); fmt.Sprint(n) != "43" {
			t.Fatalf("the transaction is not usable after paging: %v", n)
		}
		if n := firstCell(mustRun(t, editor, "SELECT g FROM pages ORDER BY g")); fmt.Sprint(n) != "1" {
			t.Fatalf("a second cursor in the transaction: %v", n)
		}
		gone := editor.Request(sqldb.QueryRequest{FetchMore: cursor})
		if !strings.Contains(fmt.Sprint(gone["error"]), "no longer available") {
			t.Fatalf("a cursor closed by the next statement answered %#v", gone)
		}
		small := lastResult(mustRun(t, editor, "SELECT g FROM generate_series(1, 60) g"))
		rest := lastResult(editor.Request(sqldb.QueryRequest{FetchMore: small["cursor"].(string)}))
		if rows := rest["rows"].([]any); len(rows) != 10 || fmt.Sprint(rows[0].([]any)[0]) != "51" || rest["cursor"] != nil || rest["truncated"] == true {
			t.Fatalf("last page = %#v", rest)
		}
	})

	t.Run("a paged read finishes its writes before the next statement", func(t *testing.T) {
		setup := openEditor(ctx, t, s)
		mustRun(t, setup, `CREATE TABLE paged_src AS SELECT g FROM generate_series(1, 200) g;
CREATE TABLE paged_log (n int);
CREATE FUNCTION "Bump"() RETURNS int LANGUAGE plpgsql AS $$ BEGIN INSERT INTO paged_log VALUES (1); RETURN 1; END $$;
CREATE FUNCTION paged_bump() RETURNS int LANGUAGE plpgsql AS $$ BEGIN INSERT INTO paged_log VALUES (2); RETURN 2; END $$;
CREATE VIEW paged_view AS SELECT g, paged_bump() AS b FROM paged_src`)
		defer mustRun(t, setup, `DROP VIEW paged_view; DROP TABLE paged_src, paged_log; DROP FUNCTION "Bump"(), paged_bump()`)
		editor := openEditor(ctx, t, s)
		mustRun(t, editor, "BEGIN")
		for n, read := range map[int]string{1: `SELECT "Bump"() FROM paged_src`, 2: "SELECT * FROM paged_view"} {
			frame := mustRun(t, editor, read)
			statements := frame["statements"].([]any)
			if last := statements[len(statements)-1].(map[string]any); last["cursor"] == nil || len(last["rows"].([]any)) != 50 {
				t.Fatalf("%s was not paged: %#v", read, last)
			}
			if got := firstCell(mustRun(t, editor, fmt.Sprintf("SELECT count(*) FROM paged_log WHERE n = %d", n))); fmt.Sprint(got) != "200" {
				t.Fatalf("%s wrote %v of 200 rows before the next statement", read, got)
			}
		}
		mustRun(t, editor, `SELECT "Bump"() FROM paged_src`)
		mustRun(t, editor, "COMMIT")
		if got := firstCell(mustRun(t, setup, "SELECT count(*) FROM paged_log")); fmt.Sprint(got) != "600" {
			t.Fatalf("committed %v of 600 writes", got)
		}
	})

	t.Run("the rest of a paged read failing is reported, and ROLLBACK TO and COMMIT still run", func(t *testing.T) {
		editor := openEditor(ctx, t, s)
		name := fmt.Sprintf("it_boom_%d", time.Now().UnixNano())
		mustRun(t, editor, "CREATE FUNCTION "+name+"(g int) RETURNS int LANGUAGE plpgsql AS $$ BEGIN IF g > 100 THEN RAISE EXCEPTION 'boom at %', g; END IF; RETURN g; END $$")
		defer mustRun(t, editor, "DROP FUNCTION "+name+"(int)")
		last := func(frame map[string]any) map[string]any {
			statements, _ := frame["statements"].([]any)
			if len(statements) == 0 {
				return frame
			}
			return statements[len(statements)-1].(map[string]any)
		}
		paged := func() {
			t.Helper()
			if first := last(mustRun(t, editor, "SELECT "+name+"(g) FROM generate_series(1, 200) g")); first["cursor"] == nil {
				t.Fatalf("the read was not paged: %#v", first)
			}
		}
		const prefix = "The rest of the previous read failed: "

		mustRun(t, editor, "BEGIN; SAVEPOINT before_read")
		paged()
		back := last(mustRun(t, editor, "ROLLBACK TO SAVEPOINT before_read"))
		if w := fmt.Sprint(back["warning"]); !strings.HasPrefix(w, prefix) || !strings.Contains(w, "boom at 101") {
			t.Fatalf("ROLLBACK TO after a failed rest = %#v", back)
		}
		if frame := mustRun(t, editor, "SELECT 1"); frame["inTransaction"] != true || fmt.Sprint(firstCell(frame)) != "1" {
			t.Fatalf("ROLLBACK TO did not recover the transaction: %#v", frame)
		}

		paged()
		refused := editor.Request(sqldb.QueryRequest{Query: "SELECT 2"})
		if e := fmt.Sprint(refused["error"]); !strings.HasPrefix(e, prefix) || !strings.Contains(e, "boom at 101") || refused["errorRange"] != nil {
			t.Fatalf("a statement after a failed rest answered %#v", refused)
		}
		mustRun(t, editor, "ROLLBACK")

		mustRun(t, editor, "BEGIN")
		paged()
		commit := mustRun(t, editor, "COMMIT")
		if res := last(commit); res["commandTag"] != "ROLLBACK" || !strings.HasPrefix(fmt.Sprint(res["warning"]), prefix) || commit["inTransaction"] != nil {
			t.Fatalf("COMMIT after a failed rest = %#v", commit)
		}
	})

	t.Run("a write past the row limit is not undone", func(t *testing.T) {
		editor := openEditor(ctx, t, s)
		mustRun(t, editor, "CREATE TEMP TABLE lim AS SELECT g FROM generate_series(1, 200) g")
		if frame := mustRun(t, editor, "UPDATE lim SET g = -g RETURNING g"); frame["truncated"] != true {
			t.Fatalf("frame = %#v", frame["truncated"])
		}
		if n := firstCell(mustRun(t, editor, "SELECT count(*) FROM lim WHERE g < 0")); fmt.Sprint(n) != "200" {
			t.Fatalf("updated rows = %v, want 200", n)
		}
	})

	t.Run("closing the session mid-query is safe", func(t *testing.T) {
		for _, readOnly := range []bool{false, true} {
			closing := connectIntegration(ctx, t, cfg, map[string]any{"read_only": readOnly})
			editor := openEditor(ctx, t, closing)
			editor.Send(sqldb.QueryRequest{Query: "SELECT pg_sleep(3)", RequestID: "sleep"})
			deadline := time.Now().Add(3 * time.Second)
			for activeQueries(ctx, t, s, "pg_sleep(3)") == 0 {
				if time.Now().After(deadline) {
					t.Fatal("the sleep never started")
				}
				time.Sleep(50 * time.Millisecond)
			}
			if err := closing.Close(); err != nil {
				t.Fatal(err)
			}
			waitNoActive(ctx, t, s, "pg_sleep(3)")
		}
	})

	t.Run("frames report an open transaction", func(t *testing.T) {
		editor := openEditor(ctx, t, s)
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

	t.Run("closing the session closes the editor connection", func(t *testing.T) {
		closing := connectIntegration(ctx, t, cfg, nil)
		pid := firstCell(mustRun(t, openEditor(ctx, t, closing), "SELECT pg_backend_pid()"))
		if err := closing.Close(); err != nil {
			t.Fatal(err)
		}
		pool, err := s.poolFor(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			var n int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1", pid).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("editor connection %v outlived its session", pid)
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
}
