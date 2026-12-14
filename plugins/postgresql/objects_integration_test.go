package postgresql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

type objectsEnv struct {
	ctx  context.Context
	s    *Session
	pool *pgxpool.Pool
}

func (e objectsEnv) call(t *testing.T, handle plugin.Handler, params map[string]string, body any) (any, error) {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
	}
	return handle(plugin.NewRequestContext(e.ctx, plugin.User{}, e.s, params, nil, raw))
}

func (e objectsEnv) scalar(t *testing.T, sql string) string {
	t.Helper()
	var out string
	if err := e.pool.QueryRow(e.ctx, sql).Scan(&out); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func TestDatabaseObjectsIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	sess, err := connect(ctx, plugin.ConnectConfig{Config: integrationConfig(ctx, t), Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)
	pool, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	if _, err := pool.Exec(ctx, `
DROP SCHEMA IF EXISTS obj_it CASCADE;
DROP EXTENSION IF EXISTS hstore;
CREATE SCHEMA obj_it;
CREATE TABLE obj_it.items (id int PRIMARY KEY, price int, touched int DEFAULT 0);
CREATE FUNCTION obj_it.touch() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN NEW.touched := NEW.touched + 1; RETURN NEW; END $$;
CREATE FUNCTION obj_it.double(x int) RETURNS int LANGUAGE sql AS $$ SELECT x * 2 $$;
CREATE FUNCTION obj_it.other() RETURNS int LANGUAGE sql AS $$ SELECT 0 $$;
CREATE VIEW obj_it.cheap WITH (security_barrier = true) AS SELECT id FROM obj_it.items WHERE price < 10;
CREATE MATERIALIZED VIEW obj_it.snap AS SELECT id FROM obj_it.items;
INSERT INTO obj_it.items VALUES (1, 5), (2, 50);
`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS obj_it CASCADE; DROP EXTENSION IF EXISTS hstore`)
	}()
	e := objectsEnv{ctx: ctx, s: s, pool: pool}
	t.Run("extensions", e.extensions)
	t.Run("triggers", e.triggers)
	t.Run("view", e.view)
	t.Run("function", e.function)
}

func (e objectsEnv) extensions(t *testing.T) {
	db := map[string]string{"database": "shellcn"}
	installed := func() map[string]bool {
		out, err := e.call(t, listExtensions, db, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, r := range rowsOf(t, out) {
			got[fmt.Sprint(r["name"])] = r["installed"] == true
		}
		return got
	}
	if got := installed(); got["hstore"] || !got["plpgsql"] {
		t.Fatalf("before install: hstore %v plpgsql %v", got["hstore"], got["plpgsql"])
	}
	if _, err := e.call(t, createExtension, db, map[string]any{"name": "hstore", "schema": "obj_it"}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if !installed()["hstore"] || e.scalar(t, `SELECT n.nspname FROM pg_extension x JOIN pg_namespace n ON n.oid = x.extnamespace WHERE extname = 'hstore'`) != "obj_it" {
		t.Fatal("hstore is not installed in obj_it")
	}
	available, err := e.call(t, listExtensions, map[string]string{"database": "shellcn", "available": "1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rowsOf(t, available) {
		if r["installed"] == true {
			t.Fatalf("the install picker offers %v, which is installed", r["name"])
		}
	}
	if _, err := e.pool.Exec(e.ctx, `CREATE TABLE obj_it.tagged (tags obj_it.hstore)`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.call(t, dropExtension, map[string]string{"database": "shellcn", "name": "hstore"}, map[string]any{}); err == nil {
		t.Fatal("dropping an extension in use without cascade must fail")
	}
	if _, err := e.call(t, dropExtension, map[string]string{"database": "shellcn", "name": "hstore"}, map[string]any{"cascade": true}); err != nil {
		t.Fatalf("drop cascade: %v", err)
	}
	if installed()["hstore"] {
		t.Fatal("hstore is still installed")
	}
}

func (e objectsEnv) triggers(t *testing.T) {
	table := map[string]string{"database": "shellcn", "schema": "obj_it", "table": "items"}
	fns, err := e.call(t, listTriggerFunctions, map[string]string{"database": "shellcn"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var oid string
	for _, r := range rowsOf(t, fns) {
		if r["name"] == "obj_it.touch" {
			oid = fmt.Sprint(r["oid"])
		}
		if r["name"] == "obj_it.double" || r["name"] == "obj_it.other" {
			t.Fatalf("%v is not a trigger function", r["name"])
		}
	}
	if oid == "" {
		t.Fatal("obj_it.touch is not offered")
	}
	if _, err := e.call(t, createTrigger, table, map[string]any{"name": "touch_price", "timing": "BEFORE", "events": []string{"UPDATE"}, "level": "ROW", "function": oid, "when": "NEW.price IS DISTINCT FROM OLD.price"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := e.call(t, createTrigger, table, map[string]any{"name": "t2", "timing": "AFTER", "events": []string{"INSERT"}, "level": "ROW", "function": e.scalar(t, `SELECT 'obj_it.double(int)'::regprocedure::oid::text`)}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("a function that is not a trigger function: %v", err)
	}
	list := func() map[string]any {
		out, err := e.call(t, listTriggers, table, nil)
		if err != nil {
			t.Fatal(err)
		}
		rows := rowsOf(t, out)
		if len(rows) != 1 {
			t.Fatalf("triggers = %v", rows)
		}
		return rows[0]
	}
	if r := list(); r["timing"] != "BEFORE" || r["events"] != "UPDATE" || r["level"] != "ROW" || r["function"] != "obj_it.touch" || r["enabled"] != true || r["table"] != "items" {
		t.Fatalf("trigger row = %v", r)
	}
	bump := func() string {
		if _, err := e.pool.Exec(e.ctx, `UPDATE obj_it.items SET price = price + 1 WHERE id = 1`); err != nil {
			t.Fatal(err)
		}
		return e.scalar(t, `SELECT touched::text FROM obj_it.items WHERE id = 1`)
	}
	if got := bump(); got != "1" {
		t.Fatalf("the trigger did not fire: touched = %s", got)
	}
	named := map[string]string{"database": "shellcn", "schema": "obj_it", "table": "items", "name": "touch_price"}
	if _, err := e.call(t, disableTrigger, named, nil); err != nil {
		t.Fatal(err)
	}
	if r := list(); r["enabled"] != false {
		t.Fatalf("disabled trigger row = %v", r)
	}
	if got := bump(); got != "1" {
		t.Fatalf("a disabled trigger fired: touched = %s", got)
	}
	if _, err := e.call(t, enableTrigger, named, nil); err != nil {
		t.Fatal(err)
	}
	if got := bump(); got != "2" {
		t.Fatalf("the enabled trigger did not fire: touched = %s", got)
	}
	if _, err := e.call(t, dropTrigger, named, nil); err != nil {
		t.Fatal(err)
	}
	out, err := e.call(t, listTriggers, table, nil)
	if err != nil || len(rowsOf(t, out)) != 0 {
		t.Fatalf("after drop: %v %v", out, err)
	}
}

func (e objectsEnv) view(t *testing.T) {
	params := map[string]string{"database": "shellcn", "schema": "obj_it", "table": "cheap"}
	src, err := e.call(t, viewSource, params, nil)
	if err != nil {
		t.Fatal(err)
	}
	original := src.(string)
	if !strings.HasPrefix(original, `CREATE OR REPLACE VIEW "obj_it"."cheap" AS`) {
		t.Fatalf("source = %q", original)
	}
	edited := strings.Replace(original, "< 10", "< 100", 1)
	saved, err := e.call(t, replaceView, params, map[string]any{"content": edited, "original": original})
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if got := saved.(sourceSaved).Content; !strings.Contains(got, "100") {
		t.Fatalf("saved content = %q", got)
	}
	if got := e.scalar(t, `SELECT count(*)::text FROM obj_it.cheap`); got != "2" {
		t.Fatalf("the view was not replaced: %s rows", got)
	}
	if got := e.scalar(t, `SELECT array_to_string(reloptions, ',') FROM pg_class WHERE oid = 'obj_it.cheap'::regclass`); got != "security_barrier=true" {
		t.Fatalf("view options = %q", got)
	}
	if _, err := e.call(t, replaceView, params, map[string]any{"content": edited, "original": original}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("a stale original must conflict: %v", err)
	}
	if _, err := e.call(t, replaceView, params, map[string]any{"content": edited}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("a save without its baseline must conflict: %v", err)
	}
	upper := strings.Replace(edited, `"cheap"`, `"CHEAP"`, 1)
	if _, err := e.call(t, replaceView, params, map[string]any{"content": upper, "force": true}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf(`a header naming "CHEAP" must be refused for cheap: %v`, err)
	}
	injected := `CREATE OR REPLACE VIEW "obj_it"."cheap" AS SELECT id FROM obj_it.items; DROP TABLE obj_it.items`
	if _, err := e.call(t, replaceView, params, map[string]any{"content": injected, "force": true}); err == nil {
		t.Fatal("a second statement must be refused")
	}
	if got := e.scalar(t, `SELECT to_regclass('obj_it.items')::text`); got != "obj_it.items" {
		t.Fatal("the second statement ran")
	}
	other := `CREATE OR REPLACE VIEW "obj_it"."other" AS SELECT 1`
	if _, err := e.call(t, replaceView, params, map[string]any{"content": other, "force": true}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("another view's header: %v", err)
	}
	snap := map[string]string{"database": "shellcn", "schema": "obj_it", "table": "snap"}
	if _, err := e.call(t, replaceView, snap, map[string]any{"content": `CREATE OR REPLACE VIEW "obj_it"."snap" AS SELECT 1 AS id`, "force": true}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("a materialized view: %v", err)
	}
}

func (e objectsEnv) function(t *testing.T) {
	oid := e.scalar(t, `SELECT 'obj_it.double(int)'::regprocedure::oid::text`)
	params := map[string]string{"database": "shellcn", "oid": oid}
	src, err := e.call(t, functionSource, params, nil)
	if err != nil {
		t.Fatal(err)
	}
	original := src.(string)
	edited := strings.Replace(original, "x * 2", "x * 3", 1)
	if edited == original {
		t.Fatalf("source = %q", original)
	}
	saved, err := e.call(t, replaceFunction, params, map[string]any{"content": edited, "original": original})
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if !strings.Contains(saved.(sourceSaved).Content, "x * 3") || e.scalar(t, `SELECT obj_it.double(2)::text`) != "6" {
		t.Fatal("the function was not replaced")
	}
	if _, err := e.call(t, replaceFunction, params, map[string]any{"content": edited, "original": original}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("a stale original must conflict: %v", err)
	}
	for name, script := range map[string]string{
		"new signature":    `CREATE OR REPLACE FUNCTION obj_it.double(x bigint) RETURNS bigint LANGUAGE sql AS $$ SELECT x * 4 $$`,
		"another function": `CREATE OR REPLACE FUNCTION obj_it.other() RETURNS int LANGUAGE sql AS $$ SELECT 42 $$`,
	} {
		if _, err := e.call(t, replaceFunction, params, map[string]any{"content": script, "force": true}); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Errorf("%s: err = %v, want refused", name, err)
		}
	}
	if got := e.scalar(t, `SELECT count(*)::text FROM pg_proc WHERE proname = 'double' AND pronamespace = 'obj_it'::regnamespace`); got != "1" {
		t.Fatalf("a refused save left %s functions named double", got)
	}
	if got := e.scalar(t, `SELECT obj_it.other()::text`); got != "0" {
		t.Fatal("a refused save changed another function")
	}
	twoStatements := `CREATE OR REPLACE FUNCTION obj_it.double(x int) RETURNS int LANGUAGE sql AS $$ SELECT x $$; DROP TABLE obj_it.items`
	if _, err := e.call(t, replaceFunction, params, map[string]any{"content": twoStatements, "force": true}); err == nil {
		t.Fatal("a second statement must be refused")
	}
	if got := e.scalar(t, `SELECT to_regclass('obj_it.items')::text`); got != "obj_it.items" {
		t.Fatal("the second statement ran")
	}
}

func rowsOf(t *testing.T, out any) []plugin.TableRow {
	t.Helper()
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var page plugin.Page[plugin.TableRow]
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("not a page of rows: %s", raw)
	}
	return page.Items
}
