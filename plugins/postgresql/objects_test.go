package postgresql

import (
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestExtensionStatementsQuoteEveryName(t *testing.T) {
	got, err := createExtensionSQL(extensionCreateRequest{Name: `uuid-ossp`, Schema: `ext"s`, Cascade: true})
	if err != nil || got != `CREATE EXTENSION "uuid-ossp" WITH SCHEMA "ext""s" CASCADE` {
		t.Fatalf("create = %q, %v", got, err)
	}
	if got, err := createExtensionSQL(extensionCreateRequest{Name: "hstore"}); err != nil || got != `CREATE EXTENSION "hstore"` {
		t.Fatalf("plain create = %q, %v", got, err)
	}
	if got, err := dropExtensionSQL("hstore", true); err != nil || got != `DROP EXTENSION "hstore" CASCADE` {
		t.Fatalf("drop = %q, %v", got, err)
	}
	if _, err := createExtensionSQL(extensionCreateRequest{Name: " "}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("blank name: %v", err)
	}
}

func TestCreateTriggerStatement(t *testing.T) {
	req := triggerRequest{Name: "audit it", Timing: "BEFORE", Events: []any{"update", "INSERT", "update"}, Level: "ROW", When: "NEW.price <> OLD.price"}
	got, err := createTriggerSQL("app", "items", req, "app", "touch")
	want := `CREATE TRIGGER "audit it" BEFORE UPDATE OR INSERT ON "app"."items" FOR EACH ROW WHEN (NEW.price <> OLD.price) EXECUTE FUNCTION "app"."touch"()`
	if err != nil || got != want {
		t.Fatalf("got %q, %v\nwant %q", got, err, want)
	}
	for name, bad := range map[string]triggerRequest{
		"timing":       {Name: "t", Timing: "DURING", Events: []any{"INSERT"}, Level: "ROW"},
		"level":        {Name: "t", Timing: "AFTER", Events: []any{"INSERT"}, Level: "EACH"},
		"no event":     {Name: "t", Timing: "AFTER", Events: []any{}, Level: "ROW"},
		"bad event":    {Name: "t", Timing: "AFTER", Events: []any{"SELECT"}, Level: "ROW"},
		"second stmt":  {Name: "t", Timing: "AFTER", Events: []any{"INSERT"}, Level: "ROW", When: "true); DROP TABLE x; --"},
		"comment":      {Name: "t", Timing: "AFTER", Events: []any{"INSERT"}, Level: "ROW", When: "true /* x */"},
		"line comment": {Name: "t", Timing: "AFTER", Events: []any{"INSERT"}, Level: "ROW", When: "true -- x"},
	} {
		if _, err := createTriggerSQL("app", "items", bad, "app", "touch"); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Errorf("%s: err = %v, want invalid input", name, err)
		}
	}
}

func TestViewBodyKeepsTheOpenedViewOnly(t *testing.T) {
	body, err := viewBody("create  or replace\nVIEW \"app\".\"v\" AS\n  SELECT 1;\n", "app", "v")
	if err != nil || body != "SELECT 1" {
		t.Fatalf("body = %q, %v", body, err)
	}
	for name, script := range map[string]string{
		"other view":   `CREATE OR REPLACE VIEW "app"."w" AS SELECT 1`,
		"other schema": `CREATE OR REPLACE VIEW "other"."v" AS SELECT 1`,
		"no header":    `SELECT 1`,
		"unquoted":     `CREATE OR REPLACE VIEW app.v AS SELECT 1`,
		"no query":     `CREATE OR REPLACE VIEW "app"."v" AS ;`,
	} {
		if _, err := viewBody(script, "app", "v"); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Errorf("%s: err = %v, want invalid input", name, err)
		}
	}
}

func TestReplacedViewKeepsItsOptions(t *testing.T) {
	got, err := withOptions([]string{"security_barrier=true", "check_option=local"})
	if err != nil || got != " WITH (security_barrier = 'true', check_option = 'local')" {
		t.Fatalf("got %q, %v", got, err)
	}
	if got, err := withOptions(nil); err != nil || got != "" {
		t.Fatalf("no options: %q, %v", got, err)
	}
	if _, err := withOptions([]string{"x) AS SELECT 1; --=y"}); err == nil {
		t.Fatal("an unexpected option key must be refused")
	}
}

func TestRoutineEditorAcceptsOnlyAReplace(t *testing.T) {
	for script, ok := range map[string]bool{
		"CREATE OR REPLACE FUNCTION app.f() RETURNS int AS $$ SELECT 1 $$ LANGUAGE sql":      true,
		"\n create or replace procedure app.p() LANGUAGE sql AS $$ SELECT 1 $$":              true,
		"CREATE FUNCTION app.f() RETURNS int AS $$ SELECT 1 $$ LANGUAGE sql":                 false,
		"DROP FUNCTION app.f(); CREATE OR REPLACE FUNCTION app.f() RETURNS int LANGUAGE sql": false,
	} {
		if routineHead.MatchString(script) != ok {
			t.Errorf("%q: accepted = %v", script, !ok)
		}
	}
}

func TestReadOnlyBlocksChangingRoutes(t *testing.T) {
	if got := (&Session{}).BlockedRoutes(); got != nil {
		t.Fatalf("a writable connection blocks %v", got)
	}
	blocked := (&Session{opts: options{ReadOnly: true}}).BlockedRoutes()
	for _, id := range []string{"postgresql.function.replace", "postgresql.view.replace", "postgresql.extension.create", "postgresql.trigger.create", "postgresql.table.row.update", "postgresql.session.terminate"} {
		if blocked[id] == "" {
			t.Errorf("%s stays open on a read-only connection", id)
		}
	}
	for _, id := range []string{"postgresql.query", "postgresql.query.cancel", "postgresql.view.source", "postgresql.extensions.list"} {
		if _, ok := blocked[id]; ok {
			t.Errorf("%s is blocked on a read-only connection", id)
		}
	}
}

func TestViewHeaderMatchesTheQuotedNameExactly(t *testing.T) {
	if _, err := viewBody(`create or replace view "s"."v" as select 1`, "s", "v"); err != nil {
		t.Fatalf("lower-case keywords refused: %v", err)
	}
	if _, err := viewBody(`CREATE OR REPLACE VIEW "s"."V" AS SELECT 1`, "s", "v"); err == nil {
		t.Fatal(`"V" accepted for view v`)
	}
	if _, err := viewBody(`CREATE OR REPLACE VIEW "S"."v" AS SELECT 1`, "s", "v"); err == nil {
		t.Fatal(`schema "S" accepted for schema s`)
	}
}
