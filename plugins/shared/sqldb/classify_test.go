package sqldb

import (
	"reflect"
	"testing"
)

func TestSplitStatementsPostgres(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"quoted semicolon", "select ';' as semi; select 2;", []string{"select ';' as semi", "select 2"}},
		{"dollar body", "CREATE FUNCTION f() RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$; SELECT 1", []string{"CREATE FUNCTION f() RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$", "SELECT 1"}},
		{"tagged dollar body", "DO $fn$ BEGIN PERFORM 1; PERFORM '$$'; END $fn$; select 3", []string{"DO $fn$ BEGIN PERFORM 1; PERFORM '$$'; END $fn$", "select 3"}},
		{"positional param is not a quote", "select $1; select 2", []string{"select $1", "select 2"}},
		{"trailing comment dropped", "SELECT 1; -- don't", []string{"SELECT 1"}},
		{"apostrophe in line comment", "-- it's fine\nSELECT 1; SELECT 2", []string{"-- it's fine\nSELECT 1", "SELECT 2"}},
		{"semicolon in block comment", "/* a; it's */ SELECT 1", []string{"/* a; it's */ SELECT 1"}},
		{"nested block comment", "/* outer /* inner; */ still; */ SELECT 1; SELECT 2", []string{"/* outer /* inner; */ still; */ SELECT 1", "SELECT 2"}},
		{"backslash is literal in standard strings", `SELECT 'a\'; SELECT 2`, []string{`SELECT 'a\'`, "SELECT 2"}},
		{"escape string", `SELECT E'a\'; b'; SELECT 2`, []string{`SELECT E'a\'; b'`, "SELECT 2"}},
		{"quoted identifier", `SELECT 1 AS "a;b"; SELECT 2`, []string{`SELECT 1 AS "a;b"`, "SELECT 2"}},
		{"empty statements", " ; ;; SELECT 1 ;", []string{"SELECT 1"}},
		{
			"begin atomic body",
			"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; SELECT 2; END; SELECT 3",
			[]string{"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; SELECT 2; END", "SELECT 3"},
		},
		{
			"begin atomic with case end",
			"CREATE PROCEDURE p() BEGIN ATOMIC SELECT CASE WHEN true THEN 1 END; END; SELECT 4",
			[]string{"CREATE PROCEDURE p() BEGIN ATOMIC SELECT CASE WHEN true THEN 1 END; END", "SELECT 4"},
		},
		{"plain begin still splits", "BEGIN; SELECT 1; COMMIT", []string{"BEGIN", "SELECT 1", "COMMIT"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SplitStatements(PostgresSyntax, tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SplitStatements(%q)\n got %#v\nwant %#v", tc.in, got, tc.want)
			}
		})
	}
}

func TestSplitStatementsMySQL(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"backslash escape", `SELECT 'a\'; b'; SELECT 2`, []string{`SELECT 'a\'; b'`, "SELECT 2"}},
		{"double quoted string", `SELECT "a;b"; SELECT 2`, []string{`SELECT "a;b"`, "SELECT 2"}},
		{"backtick identifier", "SELECT 1 AS `a;b`; SELECT 2", []string{"SELECT 1 AS `a;b`", "SELECT 2"}},
		{"hash comment", "SELECT 1; # it's ; done\nSELECT 2", []string{"SELECT 1", "# it's ; done\nSELECT 2"}},
		{"dollar is not a quote", "SELECT 1 AS $$a; SELECT 2", []string{"SELECT 1 AS $$a", "SELECT 2"}},
		{
			"procedure body",
			"CREATE PROCEDURE p() BEGIN IF 1 THEN SELECT 1; END IF; SELECT 2; END; CALL p()",
			[]string{"CREATE PROCEDURE p() BEGIN IF 1 THEN SELECT 1; END IF; SELECT 2; END", "CALL p()"},
		},
		{
			"delimiter command",
			"DELIMITER //\nCREATE PROCEDURE p() BEGIN SELECT 1; END//\nDELIMITER ;\nCALL p();",
			[]string{"CREATE PROCEDURE p() BEGIN SELECT 1; END", "CALL p()"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SplitStatements(MySQLSyntax, tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SplitStatements(%q)\n got %#v\nwant %#v", tc.in, got, tc.want)
			}
		})
	}
}

func TestClassifyReadOnlyStatements(t *testing.T) {
	for _, syntax := range []Syntax{PostgresSyntax, MySQLSyntax} {
		for _, sql := range []string{
			"select * from accounts",
			"WITH q AS (SELECT 1) SELECT * FROM q",
			"show search_path",
			"explain select 1",
			"EXPLAIN ANALYZE SELECT * FROM t",
			"(SELECT 1) UNION (SELECT 2)",
			"/* note */ SELECT 1",
			"-- note\nSELECT 'delete from t; drop table t'",
			"TABLE accounts",
			"VALUES (1), (2)",
			"SELECT pg_sleep(1)",
			"SELECT updated_at, deleted FROM t",
		} {
			c := Classify(syntax, sql)
			if !c.ReadOnly || c.Destructive {
				t.Errorf("%v: %q classified %+v, want read-only", syntax, sql, c)
			}
		}
	}
}

func TestClassifyBlocksDisguisedWrites(t *testing.T) {
	cases := map[Syntax][]string{
		PostgresSyntax: {
			"WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d",
			"EXPLAIN ANALYZE DELETE FROM t",
			"EXPLAIN (ANALYZE, BUFFERS) UPDATE t SET a = 1",
			"SELECT * INTO new_table FROM t",
			"SELECT nextval('s')",
			"SELECT setval('s', 1)",
			"SELECT set_config('default_transaction_read_only', 'off', false)",
			"SELECT pg_terminate_backend(42)",
			`SELECT "set_config"('default_transaction_read_only','off',false)`,
			`SELECT pg_catalog."pg_terminate_backend"(123)`,
			`SELECT pg_catalog.pg_cancel_backend(123)`,
			`SELECT "nextval"('s')`,
			`SELECT "pg_catalog"."setval"('s', 1)`,
			`SELECT "SET_CONFIG"('a', 'b', false)`,
			`SELECT "lo_unlink"(1)`,
			`SELECT public."dblink_exec"('x', 'y')`,
			`SELECT pg_advisory_lock(1)`,
			`SELECT U&"\0073et_config"('transaction_read_only', 'off', true)`,
			`SELECT u&"\0070g_cancel_backend"(0)`,
			`SELECT U&"!0070g_advisory_lock" UESCAPE '!' (42)`,
			`SELECT pg_catalog.U&"pg_terminate\+00005Fbackend"(1)`,
			`SELECT U&"\zzzz"(1)`,
			`SELECT pg_try_advisory_lock(1)`,
			`SELECT pg_try_advisory_lock_shared(1)`,
			`SELECT pg_try_advisory_xact_lock(1)`,
			`SELECT pg_advisory_lock_shared(1)`,
			`SELECT pg_logical_emit_message(false, 'p', 'x')`,
			`SELECT pg_stat_reset()`,
			`SELECT pg_stat_reset_shared('bgwriter')`,
			`SELECT dblink_connect('c', 'dbname=x')`,
			`SELECT dblink_send_query('c', 'DELETE FROM t')`,
			`SELECT dblink_open('c', 'SELECT 1')`,
			`SELECT pg_promote()`,
			`SELECT pg_log_backend_memory_contexts(1)`,
			`SELECT pg_replication_origin_create('o')`,
			`SELECT query_to_xml('SELECT pg_terminate_backend(1)', true, true, '')`,
			`SELECT query_to_xmlschema('SELECT 1', true, true, '')`,
			`SELECT query_to_xml_and_xmlschema('SELECT 1', true, true, '')`,
			`SELECT cursor_to_xml('c', 1, true, true, '')`,
			`SELECT * FROM ts_stat('SELECT to_tsvector(pg_stat_reset()::text)')`,
			`SELECT ts_rewrite('a'::tsquery, 'SELECT t, s FROM aliases')`,
			`SELECT pg_create_physical_replication_slot('s')`,
			`SELECT pg_copy_logical_replication_slot('a', 'b')`,
			`SELECT pg_replication_slot_advance('s', '0/0')`,
			`SELECT * FROM pg_logical_slot_get_changes('s', NULL, NULL)`,
			`SELECT pg_wal_replay_pause()`,
			`SELECT pg_backup_start('l')`,
			`SELECT pg_file_unlink('x')`,
			`SELECT pg_ls_dir('.')`,
			`SELECT pg_ls_logdir()`,
			`SELECT pg_read_file('postgresql.conf')`,
			`SELECT pg_stat_file('postgresql.conf')`,
			`SELECT pg_stat_statements_reset()`,
			`SELECT lo_open(1, 262144)`,
			"/* c */ DROP TABLE t",
			"-- c\nDROP TABLE t",
			"(DELETE FROM t)",
			"MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN DELETE",
			"COPY t TO '/tmp/x'",
			"DO $$ BEGIN DELETE FROM t; END $$",
			"CALL p()",
			"SET default_transaction_read_only = off",
			"BEGIN READ WRITE",
			"VACUUM t",
			"ANALYZE t",
			"REFRESH MATERIALIZED VIEW v",
			"something_unknown t",
		},
		MySQLSyntax: {
			"SELECT * FROM t INTO OUTFILE '/tmp/x'",
			"/*!50000 DROP TABLE t */",
			"SELECT 1; /*! DELETE FROM t */",
			"REPLACE INTO t VALUES (1)",
			"RENAME TABLE a TO b",
			"LOAD DATA INFILE 'x' INTO TABLE t",
			"SET GLOBAL read_only = 0",
			"KILL 12",
			"FLUSH PRIVILEGES",
			"HANDLER t OPEN",
			// Under NO_BACKSLASH_ESCAPES the string ends at the backslash.
			`SELECT '\' INTO OUTFILE '/tmp/x' -- '`,
			`SELECT "\" INTO DUMPFILE '/tmp/x' -- "`,
			"SELECT `get_lock`('a', 1)",
		},
	}
	for syntax, list := range cases {
		for _, sql := range list {
			c := Classify(syntax, sql)
			if c.ReadOnly {
				t.Errorf("%v: %q classified read-only", syntax, sql)
			}
		}
	}
}

func TestClassifyDestructiveRequiresConfirmation(t *testing.T) {
	for _, sql := range []string{
		"update accounts set locked = true",
		"delete from accounts",
		"truncate table audit_log",
		"/* x */ DROP TABLE t2",
		"insert into t values (1)",
		"WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d",
		"EXPLAIN ANALYZE DELETE FROM t",
		"SELECT * INTO new_table FROM t",
		"something_unknown t",
		"SET GLOBAL read_only = 0",
	} {
		syntax := PostgresSyntax
		if sql == "SET GLOBAL read_only = 0" {
			syntax = MySQLSyntax
		}
		if c := Classify(syntax, sql); !c.Destructive {
			t.Errorf("%q should require confirmation: %+v", sql, c)
		}
	}
}

func TestClassifySessionStatements(t *testing.T) {
	for _, sql := range []string{"BEGIN", "START TRANSACTION", "COMMIT", "ROLLBACK", "SAVEPOINT a", "RELEASE SAVEPOINT a", "SET search_path = app", "USE shop"} {
		c := Classify(MySQLSyntax, sql)
		if c.Destructive {
			t.Errorf("%q should not need confirmation: %+v", sql, c)
		}
	}
	for _, sql := range []string{"BEGIN", "START TRANSACTION READ ONLY", "COMMIT", "ROLLBACK"} {
		if c := Classify(PostgresSyntax, sql); !c.ReadOnly {
			t.Errorf("transaction control %q should be allowed in read-only mode: %+v", sql, c)
		}
	}
	for _, sql := range []string{"SET search_path = app", "USE shop", "START TRANSACTION READ WRITE"} {
		if c := Classify(MySQLSyntax, sql); c.ReadOnly {
			t.Errorf("%q must not be allowed in read-only mode: %+v", sql, c)
		}
	}
}

func TestClassifyQuotedIdentifiersThatAreNotCalls(t *testing.T) {
	for _, sql := range []string{
		`SELECT "nextval" FROM t`,
		`SELECT "set_config" AS c, "delete" FROM t`,
		`SELECT * FROM "insert"`,
		`SELECT U&"\0063ol" FROM t`,
		`SELECT U&"!0063ol" UESCAPE '!' FROM t`,
		`SELECT U&"\0063ount"(*) FROM t`,
	} {
		if c := Classify(PostgresSyntax, sql); !c.ReadOnly {
			t.Errorf("%q classified %+v, want read-only", sql, c)
		}
	}
}

func TestIsTransactionControl(t *testing.T) {
	for sql, want := range map[string]bool{
		"BEGIN":                      true,
		"start transaction":          true,
		"/* x */ COMMIT":             true,
		"ROLLBACK TO SAVEPOINT a":    true,
		"END":                        true,
		"SELECT 1":                   false,
		"SELECT 'commit'":            false,
		"set transaction read write": true,
	} {
		if got := IsTransactionControl(PostgresSyntax, sql); got != want {
			t.Errorf("IsTransactionControl(%q) = %v, want %v", sql, got, want)
		}
	}
}

func TestClassifyKeyword(t *testing.T) {
	for in, want := range map[string]string{
		"/* c */ select 1":      "SELECT",
		"-- x\n  (select 1)":    "SELECT",
		"with x as (select 1) ": "WITH",
		"   ":                   "",
	} {
		if got := Classify(PostgresSyntax, in).Keyword; got != want {
			t.Errorf("keyword(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTransactionEffect(t *testing.T) {
	cases := []struct {
		syntax Syntax
		sql    string
		want   TxEffect
	}{
		{PostgresSyntax, "BEGIN", TxBegins},
		{PostgresSyntax, "start transaction read only", TxBegins},
		{PostgresSyntax, "COMMIT", TxEnds},
		{PostgresSyntax, "END", TxEnds},
		{PostgresSyntax, "ABORT", TxEnds},
		{PostgresSyntax, "ROLLBACK", TxEnds},
		{PostgresSyntax, "ROLLBACK TO SAVEPOINT a", TxNone},
		{PostgresSyntax, "ROLLBACK AND CHAIN", TxNone},
		{PostgresSyntax, "CREATE TABLE t (a int)", TxNone},
		{MySQLSyntax, "BEGIN WORK", TxBegins},
		{MySQLSyntax, "START TRANSACTION", TxBegins},
		{MySQLSyntax, "rollback work", TxEnds},
		{MySQLSyntax, "ROLLBACK TO a", TxNone},
		{MySQLSyntax, "CREATE TABLE t (a int)", TxEnds},
		{MySQLSyntax, "ALTER TABLE t ADD b int", TxEnds},
		{MySQLSyntax, "LOCK TABLES t READ", TxEnds},
		{MySQLSyntax, "SELECT 1", TxNone},
		{MySQLSyntax, "CREATE TEMPORARY TABLE t (a int)", TxNone},
		{MySQLSyntax, "XA START 'x'", TxBegins},
		{MySQLSyntax, "xa begin 'x'", TxBegins},
		{MySQLSyntax, "XA END 'x'", TxNone},
		{MySQLSyntax, "XA COMMIT 'x' ONE PHASE", TxEnds},
		{MySQLSyntax, "XA ROLLBACK 'x'", TxEnds},
		{MySQLSyntax, "XA PREPARE 'x'", TxPrepares},
	}
	for _, tc := range cases {
		if got := TransactionEffect(tc.syntax, tc.sql); got != tc.want {
			t.Errorf("%v %q = %v, want %v", tc.syntax, tc.sql, got, tc.want)
		}
	}
}

func TestImplicitCommitFollowsMySQLsList(t *testing.T) {
	cases := map[string]string{
		"CREATE TABLE t (a int)":                       "CREATE",
		"create table t select 1":                      "CREATE",
		"CREATE TEMPORARY TABLE t (a int)":             "",
		"DROP TEMPORARY TABLE t":                       "",
		"DROP DATABASE d":                              "DROP",
		"ALTER TABLE t ADD b int":                      "ALTER",
		"ALTER USER u IDENTIFIED BY 'p'":               "ALTER",
		"CREATE USER u":                                "CREATE",
		"RENAME USER a TO b":                           "RENAME",
		"RENAME TABLE a TO b":                          "RENAME",
		"TRUNCATE TABLE t":                             "TRUNCATE",
		"GRANT SELECT ON d.* TO u":                     "GRANT",
		"REVOKE SELECT ON d.* FROM u":                  "REVOKE",
		"SET PASSWORD FOR u = 'p'":                     "SET PASSWORD",
		"LOCK TABLES t READ":                           "LOCK TABLES",
		"UNLOCK TABLES":                                "UNLOCK TABLES",
		"LOCK INSTANCE FOR BACKUP":                     "",
		"SET autocommit = 1":                           "SET autocommit",
		"SET SESSION autocommit = ON":                  "SET autocommit",
		"SET autocommit = 0":                           "",
		"FLUSH PRIVILEGES":                             "FLUSH",
		"OPTIMIZE TABLE t":                             "OPTIMIZE",
		"ANALYZE TABLE t":                              "ANALYZE",
		"REPAIR TABLE t":                               "REPAIR",
		"CHECK TABLE t":                                "CHECK TABLE",
		"CHECKSUM TABLE t":                             "",
		"CACHE INDEX t IN hot":                         "CACHE INDEX",
		"LOAD INDEX INTO CACHE t":                      "LOAD INDEX",
		"LOAD DATA INFILE 'f' INTO TABLE t":            "",
		"INSTALL PLUGIN p SONAME 'p.so'":               "INSTALL",
		"UNINSTALL PLUGIN p":                           "UNINSTALL",
		"RESET MASTER":                                 "RESET",
		"RESET PERSIST":                                "",
		"START REPLICA":                                "START REPLICA",
		"STOP SLAVE":                                   "STOP SLAVE",
		"RESET REPLICA ALL":                            "RESET",
		"CHANGE REPLICATION SOURCE TO SOURCE_HOST='h'": "CHANGE REPLICATION",
		"CHANGE MASTER TO MASTER_HOST='h'":             "CHANGE MASTER",
		"START TRANSACTION":                            "",
		"INSERT INTO t VALUES (1)":                     "",
		"SELECT 1":                                     "",
	}
	for sql, want := range cases {
		if got := ImplicitCommit(MySQLSyntax, sql); got != want {
			t.Errorf("%q = %q, want %q", sql, got, want)
		}
		if got := ImplicitCommit(PostgresSyntax, sql); got != "" {
			t.Errorf("postgres %q = %q", sql, got)
		}
	}
}
