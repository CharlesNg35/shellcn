package sqldb

import (
	"reflect"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func pgDialect() Dialect {
	return Dialect{QuoteIdent: QuoteIdent, Placeholder: DollarPlaceholder, Identifiers: PostgresIdentifiers}
}

func TestDialectInsertIsDeterministicAndParameterized(t *testing.T) {
	stmt, args, err := pgDialect().Insert(`"public"."users"`, map[string]any{"email": "a@b.c", "age": float64(30)})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	want := `INSERT INTO "public"."users" ("age", "email") VALUES ($1, $2)`
	if stmt != want {
		t.Fatalf("unexpected insert:\n got %q\nwant %q", stmt, want)
	}
	if !reflect.DeepEqual(args, []any{int64(30), "a@b.c"}) {
		t.Fatalf("unexpected args (integral float must normalize to int64): %#v", args)
	}
}

func TestDialectUpdateOrdersValuesThenKey(t *testing.T) {
	stmt, args, err := pgDialect().Update(`"public"."users"`, map[string]any{"id": float64(7)}, map[string]any{"name": "x"})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	want := `UPDATE "public"."users" SET "name" = $1 WHERE "id" = $2`
	if stmt != want {
		t.Fatalf("unexpected update:\n got %q\nwant %q", stmt, want)
	}
	if !reflect.DeepEqual(args, []any{"x", int64(7)}) {
		t.Fatalf("unexpected args: %#v", args)
	}
}

func TestDialectDeleteRequiresKey(t *testing.T) {
	if _, _, err := pgDialect().Delete(`"public"."users"`, nil); err == nil {
		t.Fatal("delete without a key must be rejected so it can never wipe a table")
	}
	stmt, args, err := pgDialect().Delete(`"public"."users"`, map[string]any{"id": float64(7)})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if stmt != `DELETE FROM "public"."users" WHERE "id" = $1` || !reflect.DeepEqual(args, []any{int64(7)}) {
		t.Fatalf("unexpected delete: %q args=%#v", stmt, args)
	}
}

func TestDialectQuotesHostileColumnNames(t *testing.T) {
	stmt, _, err := pgDialect().Insert(`"t"`, map[string]any{`id"; drop table users; --`: 1})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if stmt != `INSERT INTO "t" ("id""; drop table users; --") VALUES ($1)` {
		t.Fatalf("column not quoted safely: %q", stmt)
	}
	if _, _, err := pgDialect().Insert(`"t"`, map[string]any{"": 1}); err == nil {
		t.Fatal("empty column identifier accepted")
	}
}

func TestIdentifiers(t *testing.T) {
	common := []string{"users", "Mixed Case Table", `quo"te`, "back`tick", "é表"}
	for _, ok := range append(common, " padded ") {
		for name, ids := range map[string]Identifiers{"pg": PostgresIdentifiers, "mysql": MySQLIdentifiers} {
			if got, err := ids.Existing(ok); err != nil || got != ok {
				t.Errorf("%s Existing(%q) = %q, %v", name, ok, got, err)
			}
		}
	}
	for _, bad := range []string{"", "   ", "nul\x00byte", "\xff\xfe"} {
		if _, err := MySQLIdentifiers.Existing(bad); err == nil {
			t.Errorf("Existing(%q) accepted", bad)
		}
	}
	for _, ok := range common {
		if _, err := PostgresIdentifiers.New(ok); err != nil {
			t.Errorf("New(%q) rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{" lead", "trail ", "\ttab", ""} {
		if _, err := PostgresIdentifiers.New(bad); err == nil {
			t.Errorf("New(%q) accepted surrounding whitespace", bad)
		}
	}

	if _, err := PostgresIdentifiers.Existing(strings.Repeat("a", 63)); err != nil {
		t.Errorf("63-byte PG name rejected: %v", err)
	}
	if _, err := PostgresIdentifiers.Existing(strings.Repeat("a", 64)); err == nil {
		t.Error("64-byte PG name accepted; PostgreSQL would truncate it")
	}
	multibyte := strings.Repeat("é", 32)
	if _, err := PostgresIdentifiers.Existing(multibyte); err == nil {
		t.Error("64-byte multibyte PG name accepted")
	}
	if _, err := MySQLIdentifiers.Existing(strings.Repeat("é", 64)); err != nil {
		t.Errorf("64-character MySQL name rejected: %v", err)
	}
	if _, err := MySQLIdentifiers.Existing(strings.Repeat("a", 65)); err == nil {
		t.Error("65-character MySQL name accepted")
	}
	if got := QuoteIdent(`Mixed "Case" Table`); got != `"Mixed ""Case"" Table"` {
		t.Errorf("QuoteIdent = %s", got)
	}
}

func TestSafeKeywordStaysStrict(t *testing.T) {
	if _, err := SafeKeyword("utf8mb4_unicode_ci"); err != nil {
		t.Fatalf("valid keyword rejected: %v", err)
	}
	for _, bad := range []string{"utf8 ; drop", "a b", `x"`} {
		if _, err := SafeKeyword(bad); err == nil {
			t.Errorf("SafeKeyword(%q) accepted", bad)
		}
	}
}

func TestDialectMatchesNullKeyWithoutBinding(t *testing.T) {
	stmt, args, err := pgDialect().Delete(`"t"`, map[string]any{"a": nil, "b": float64(2)})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	want := `DELETE FROM "t" WHERE "a" IS NULL AND "b" = $1`
	if stmt != want {
		t.Fatalf("unexpected null-key delete:\n got %q\nwant %q", stmt, want)
	}
	if !reflect.DeepEqual(args, []any{int64(2)}) {
		t.Fatalf("unexpected args: %#v", args)
	}
}

func TestMarkRedactedColumnTurnsOffSortAndFilter(t *testing.T) {
	patterns := plugin.DefaultColumnMask()
	secret := plugin.TableRow{"name": "api_token"}
	AnnotateTableColumn(secret, "text", false)
	MarkRedactedColumn(secret, patterns)
	if secret["sortable"] != false || secret["filterable"] != false || secret["redacted"] != true {
		t.Fatalf("redacted column = %#v", secret)
	}
	plain := plugin.TableRow{"name": "email"}
	AnnotateTableColumn(plain, "text", false)
	MarkRedactedColumn(plain, patterns)
	if plain["sortable"] != true || plain["filterable"] != true {
		t.Fatalf("plain column = %#v", plain)
	}
}

func TestAnnotateTableColumnAddsEditableRendererMetadata(t *testing.T) {
	row := plugin.TableRow{"name": "payload", "type": "jsonb"}
	AnnotateTableColumn(row, "jsonb", false)
	if row["type"] != "jsonb" {
		t.Fatalf("database type should remain visible, got %#v", row["type"])
	}
	if row["columnType"] != plugin.ColumnJSON {
		t.Fatalf("columnType = %#v, want json renderer", row["columnType"])
	}
	if row["editor"] != plugin.ColumnEditorJSON || row["editable"] != true || row["readOnly"] != false {
		t.Fatalf("editable metadata = %#v", row)
	}

	AnnotateTableColumn(row, "bigint", true)
	if row["columnType"] != plugin.ColumnNumber || row["editor"] != plugin.ColumnEditorNumber {
		t.Fatalf("numeric metadata = %#v", row)
	}
	if row["editable"] != false || row["readOnly"] != true {
		t.Fatalf("read-only metadata = %#v", row)
	}
}

func TestDDLColumnValidation(t *testing.T) {
	if _, err := DDLColumn(ColumnSpec{Name: "name", Type: "text", Nullable: true}); err != nil {
		t.Fatalf("valid column rejected: %v", err)
	}
	if col, err := DDLColumn(ColumnSpec{Name: `odd "name"`, Type: "text", Nullable: true}); err != nil || col != `"odd ""name""" text` {
		t.Fatalf("quoted identifier column = %q, %v", col, err)
	}
	if _, err := DDLColumn(ColumnSpec{Name: "", Type: "text", Nullable: true}); err == nil {
		t.Fatal("empty identifier accepted")
	}
	if _, err := DDLColumn(ColumnSpec{Name: "name", Type: "text; drop table users", Nullable: true}); err == nil {
		t.Fatal("unsafe type accepted")
	}
	if _, err := DDLColumn(ColumnSpec{Name: "created_at", Type: "timestamptz", Default: "now(); drop table users"}); err == nil {
		t.Fatal("unsafe default accepted")
	}
}

func TestParseDDLColumnsAcceptsJSONTextAreaValue(t *testing.T) {
	cols, err := ParseDDLColumns(`[{"name":"id","type":"bigserial","primary":true},{"name":"email","type":"text","nullable":false}]`)
	if err != nil {
		t.Fatalf("parse columns: %v", err)
	}
	if len(cols) != 2 || cols[0] != `"id" bigserial NOT NULL PRIMARY KEY` {
		t.Fatalf("unexpected columns: %#v", cols)
	}
}

func TestIdentifierListValueAcceptsArrayAndString(t *testing.T) {
	want := []string{`"a"`, `"b"`}
	for name, in := range map[string]any{
		"comma string": "a, b",
		"any slice":    []any{"a", "b"},
		"string slice": []string{"a", "b"},
	} {
		got, err := PostgresIdentifiers.ListValue(in, QuoteIdent)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
			t.Fatalf("%s: got %#v", name, got)
		}
	}
	if got, err := PostgresIdentifiers.ListValue([]any{"Mixed Case"}, QuoteIdent); err != nil || got[0] != `"Mixed Case"` {
		t.Fatalf("identifier with a space: %#v, %v", got, err)
	}
	if _, err := PostgresIdentifiers.ListValue([]any{""}, QuoteIdent); err == nil {
		t.Fatal("empty identifier accepted")
	}
	if _, err := PostgresIdentifiers.ListValue(42, QuoteIdent); err == nil {
		t.Fatal("non-list value accepted")
	}
}

func TestDefaultMaskCoversSecretsNotSessionSettings(t *testing.T) {
	mask := plugin.DefaultColumnMask()
	for _, column := range []string{"password_hash", "api_key", "session", "session_id", "sessionid", "session_key", "session_token", "session_data", "session_hash", "session_payload", "session_value", "session_blob", "session_state", "user_session", "auth_session", "sso_session", "admin_session", "browserSession", "oauth_session", "remember_session", "PHPSESSID", "auth_cookie"} {
		if !mask.Masks(column) {
			t.Errorf("%q is not masked", column)
		}
	}
	for _, column := range []string{"@@session.transaction_read_only", "@@SESSION.sql_mode", "session_user", "last_session_at", "sessions_count"} {
		if mask.Masks(column) {
			t.Errorf("%q is masked", column)
		}
	}
}

func TestDisplayValueFormatsBinaryIDs(t *testing.T) {
	raw := []byte{32, 90, 17, 95, 100, 227, 74, 220, 141, 56, 74, 239, 117, 197, 139, 249}
	if got := DisplayValue("id", raw); got != "205a115f-64e3-4adc-8d38-4aef75c58bf9" {
		t.Fatalf("uuid display: got %#v", got)
	}
	if got := DisplayValue("trace_id", raw); got != "205a115f-64e3-4adc-8d38-4aef75c58bf9" {
		t.Fatalf("suffix id display: got %#v", got)
	}
	if got := DisplayValue("payload", []byte("hello")); got != "hello" {
		t.Fatalf("printable bytes display: got %#v", got)
	}
	if got := DisplayValue("payload", []byte{0, 1, 2}); got != "0x000102" {
		t.Fatalf("binary payload display: got %#v", got)
	}
}

func TestDisplayValuesUsesColumnContext(t *testing.T) {
	raw := []byte{32, 90, 17, 95, 100, 227, 74, 220, 141, 56, 74, 239, 117, 197, 139, 249}
	got := DisplayValues([]string{"id", "payload"}, []any{raw, raw})
	if got[0] != "205a115f-64e3-4adc-8d38-4aef75c58bf9" || got[1] != "0x205a115f64e34adc8d384aef75c58bf9" {
		t.Fatalf("unexpected values: %#v", got)
	}
}

func TestAuditParamsExcludeRawQuery(t *testing.T) {
	params := AuditParams(QueryAudit{
		Query:        "select 'secret literal'",
		Statements:   []string{"select 'secret literal'"},
		ReadOnlyMode: true,
		RowCount:     3,
		ElapsedMS:    9,
	})
	if params["query_sha256"] == "" || params["statement_count"] != "1" || params["first_statement"] != "SELECT" {
		t.Fatalf("unexpected audit params: %#v", params)
	}
	for _, value := range params {
		if value == "select 'secret literal'" {
			t.Fatalf("raw query leaked into audit params: %#v", params)
		}
	}
}

// The default mask keeps the narrowed session names: any column ending in
// session, or in a session id, key, token, data, hash, payload or value.
func TestDefaultMaskCoversSessionColumns(t *testing.T) {
	mask := plugin.DefaultColumnMask()
	for _, column := range []string{"session", "session_id", "sessionid", "session_key", "session_token", "session_data", "session_hash", "session_payload", "session_value", "user_session", "auth_session", "sso_session", "admin_session", "browserSession", "oauth_session", "remember_session", "PHPSESSID", "auth_cookie"} {
		if !mask.Masks(column) {
			t.Errorf("%q is not masked", column)
		}
	}
	for _, column := range []string{"session_count", "sessions", "last_session_at", "email"} {
		if mask.Masks(column) {
			t.Errorf("%q is masked", column)
		}
	}
}
