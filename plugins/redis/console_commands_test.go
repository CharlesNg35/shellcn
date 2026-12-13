package redis

import (
	"errors"
	"strings"
	"testing"

	redisclient "github.com/redis/go-redis/v9"
)

// testTable is a command table as Redis 7 describes these commands.
func testTable() *commandTable {
	t := &commandTable{byName: map[string]*commandSpec{}}
	info := []any{
		[]any{"get", int64(2), []any{"readonly", "fast"}, int64(1), int64(1), int64(1), []any{"@read", "@string", "@fast"}},
		[]any{"set", int64(-3), []any{"write", "denyoom"}, int64(1), int64(1), int64(1), []any{"@write", "@string", "@slow"}},
		[]any{"hget", int64(3), []any{"readonly", "fast"}, int64(1), int64(1), int64(1), []any{"@read", "@hash", "@fast"}},
		[]any{"hgetall", int64(2), []any{"readonly"}, int64(1), int64(1), int64(1), []any{"@read", "@hash", "@slow"}},
		[]any{"flushdb", int64(-1), []any{"write"}, int64(0), int64(0), int64(0), []any{"@keyspace", "@write", "@slow", "@dangerous"}},
		[]any{"keys", int64(2), []any{"readonly"}, int64(0), int64(0), int64(0), []any{"@keyspace", "@read", "@slow", "@dangerous"}},
		[]any{"config", int64(-2), []any{}, int64(0), int64(0), int64(0), []any{"@slow"}, []any{}, []any{}, []any{
			[]any{"config|get", int64(-3), []any{"admin", "noscript", "loading", "stale"}, int64(0), int64(0), int64(0), []any{"@admin", "@slow", "@dangerous"}},
			[]any{"config|set", int64(-4), []any{"admin", "noscript", "loading", "stale"}, int64(0), int64(0), int64(0), []any{"@admin", "@slow", "@dangerous"}},
		}},
		[]any{"save", int64(1), []any{"admin", "noscript"}, int64(0), int64(0), int64(0), []any{"@admin", "@slow", "@dangerous"}},
	}
	for _, entry := range info {
		addInfo(t, entry, "")
	}
	docs := map[any]any{
		"set": map[any]any{
			"summary": "Sets the string value of a key.",
			"arguments": []any{
				map[any]any{"name": "key", "type": "key"},
				map[any]any{"name": "value", "type": "string"},
				map[any]any{"name": "condition", "type": "oneof", "flags": []any{"optional"}, "arguments": []any{
					map[any]any{"name": "nx", "type": "pure-token", "token": "NX"},
					map[any]any{"name": "xx", "type": "pure-token", "token": "XX"},
				}},
				map[any]any{"name": "seconds", "type": "integer", "token": "EX", "flags": []any{"optional"}},
			},
		},
		"hgetall": map[any]any{"summary": "Returns all fields and values in a hash.", "arguments": []any{map[any]any{"name": "key", "type": "key"}}},
		"del":     map[any]any{"summary": "Deletes keys.", "arguments": []any{map[any]any{"name": "key", "type": "key", "flags": []any{"multiple"}}}},
		"config": map[any]any{"summary": "A container for server configuration commands.", "subcommands": map[any]any{
			"config|get": map[any]any{"summary": "Returns the effective values of configuration parameters.", "arguments": []any{map[any]any{"name": "parameter", "type": "string", "flags": []any{"multiple"}}}},
		}},
	}
	for _, kv := range pairs(docs) {
		addDocs(t, strings.ToUpper(kv[0].(string)), "", kv[1])
	}
	for name := range t.byName {
		t.names = append(t.names, name)
	}
	return t
}

func TestCommandDocsRenderAsRedisSyntax(t *testing.T) {
	table := testTable()
	if got := table.byName["SET"].usage(); got != "SET key value [NX | XX] [EX seconds]" {
		t.Fatalf("SET usage = %q", got)
	}
	if got := table.byName["CONFIG GET"].usage(); got != "CONFIG GET parameter [parameter ...]" {
		t.Fatalf("CONFIG GET usage = %q", got)
	}
	if !table.byName["CONFIG"].container {
		t.Fatal("CONFIG should be a container command")
	}
}

// sharedRisks hold on every supported Redis version.
var sharedRisks = map[string]commandRisk{
	"GET k":                  riskRead,
	"KEYS *":                 riskRead,
	"HGETALL h":              riskRead,
	"HEXISTS h f":            riskRead,
	"DBSIZE":                 riskRead,
	"PING":                   riskRead,
	"INFO memory":            riskRead,
	"CLIENT LIST":            riskRead,
	"CONFIG GET maxmemory":   riskRead,
	"SLOWLOG GET 10":         riskRead,
	"MEMORY USAGE k":         riskRead,
	"COMMAND COUNT":          riskRead,
	"SET k v":                riskWrite,
	"EVAL \"return 1\" 0":    riskWrite,
	"EVALSHA abc 0":          riskWrite,
	"SCRIPT LOAD x":          riskWrite,
	"SCRIPT EXISTS abc":      riskWrite,
	"MULTI":                  riskWrite,
	"EXEC":                   riskWrite,
	"PUBLISH c m":            riskWrite,
	"NOSUCHCOMMAND":          riskDangerous,
	"SORT l":                 riskDangerous,
	"SAVE":                   riskDangerous,
	"MODULE LIST":            riskDangerous,
	"CONFIG SET maxmemory 1": riskDangerous,
	"CONFIG RESETSTAT":       riskDangerous,
	"FLUSHDB":                riskDangerous,
	"flushall":               riskDangerous,
	"DEBUG SLEEP 0":          riskDangerous,
	"SCRIPT FLUSH":           riskDangerous,
	"CLIENT KILL ID 1":       riskDangerous,
	"RESTORE k 0 x":          riskDangerous,
	"BGREWRITEAOF":           riskDangerous,
}

func checkRisks(t *testing.T, table *commandTable, cases map[string]commandRisk) {
	t.Helper()
	for line, want := range cases {
		args, err := parseCommand(line)
		if err != nil {
			t.Fatal(err)
		}
		if got := classifyCommand(table, args); got != want {
			t.Errorf("%s: risk %d, want %d", line, got, want)
		}
	}
}

func TestClassifyAgainstRedis7FailsClosed(t *testing.T) {
	table := realTable(t, redis7Fixture)
	checkRisks(t, table, sharedRisks)
	checkRisks(t, table, map[string]commandRisk{
		"EVAL_RO \"return 1\" 0": riskRead,
		"EVALSHA_RO abc 0":       riskRead,
		"FCALL_RO f 0":           riskRead,
		"SORT_RO l":              riskRead,
		"FCALL f 0":              riskWrite,
		"FUNCTION LIST":          riskWrite,
		"CLIENT SETNAME x":       riskWrite,
		"ACL WHOAMI":             riskWrite,
	})
}

func TestClassifyAgainstRedis6FailsClosed(t *testing.T) {
	table := realTable(t, redis6Fixture)
	checkRisks(t, table, sharedRisks)
	checkRisks(t, table, map[string]commandRisk{
		"CLIENT SETNAME x":  riskDangerous,
		"OBJECT ENCODING k": riskRead,
		"PUBSUB CHANNELS":   riskRead,
	})
}

func TestClassifyWithoutATableFailsClosedToTheTypedConfirm(t *testing.T) {
	checkRisks(t, nil, map[string]commandRisk{
		"HGET h f":             riskRead,
		"CONFIG GET maxmemory": riskRead,
		"CLIENT LIST":          riskRead,
		"SET k v":              riskWrite,
		"EVAL x 0":             riskDangerous,
		"FLUSHDB":              riskDangerous,
		"XFLUSHDB":             riskDangerous,
		"CFG SET maxmemory 1":  riskDangerous,
		"SOMETHINGNEW key":     riskDangerous,
	})
}

func TestRenamedCommandsClassifyAsTheirOriginal(t *testing.T) {
	table := realTable(t, redis7Fixture)
	table.aliases = map[string]string{"XFLUSHDB": "FLUSHDB", "XCONFIG": "CONFIG"}
	checkRisks(t, table, map[string]commandRisk{
		"XFLUSHDB":                riskDangerous,
		"xconfig set maxmemory 1": riskDangerous,
		"XCONFIG GET maxmemory":   riskRead,
	})
	if got := specName(table, []string{"xconfig", "set", "a", "b"}); got != "XCONFIG SET" {
		t.Fatalf("typed name = %q", got)
	}
}

func TestRealCommandDocsRenderSyntax(t *testing.T) {
	table := realTable(t, redis7Fixture)
	if got := table.byName["SET"].usage(); !strings.HasPrefix(got, "SET key value [NX | XX]") {
		t.Fatalf("SET usage = %q", got)
	}
	if !table.byName["CONFIG"].container || table.byName["CONFIG GET"] == nil {
		t.Fatal("CONFIG subcommands missing")
	}
}

func TestCompleteLineExtendsNamesAndListsChoices(t *testing.T) {
	table := testTable()
	if line, _, show := table.completeLine("hgeta", 5); line != "HGETALL " || !strings.Contains(show, "HGETALL key") {
		t.Fatalf("unique prefix: %q %q", line, show)
	}
	if line, _, show := table.completeLine("hg", 2); line != "HGET" || show != "" {
		t.Fatalf("common prefix: %q %q", line, show)
	}
	if line, _, show := table.completeLine("HGET", 4); line != "HGET" || !strings.Contains(show, "HGETALL") {
		t.Fatalf("ambiguous name lists the choices: %q %q", line, show)
	}
	if line, _, _ := table.completeLine("config g", 8); line != "config GET " {
		t.Fatalf("subcommand: %q", line)
	}
	if _, _, show := table.completeLine("SET k ", 6); !strings.Contains(show, "[NX | XX]") {
		t.Fatalf("Tab inside a command shows its syntax: %q", show)
	}
}

func TestFormatReplyMatchesRedisCli(t *testing.T) {
	plain := func(s string) string {
		for _, code := range []string{ansiDim, ansiRed, ansiReset} {
			s = strings.ReplaceAll(s, code, "")
		}
		return s
	}
	cases := []struct {
		value  any
		status bool
		want   string
	}{
		{"OK", true, "OK"},
		{"hello world", false, `"hello world"`},
		{"a\"b\n\x01é", false, `"a\"b\n\x01é"`},
		{int64(42), false, "(integer) 42"},
		{nil, false, "(nil)"},
		{[]any{}, false, "(empty array)"},
		{[]any{"a", []any{"b", int64(2)}}, false, "1) \"a\"\n2) 1) \"b\"\n   2) (integer) 2"},
		{map[any]any{"f": "v"}, false, `1# "f" => "v"`},
		{float64(1.5), false, "(double) 1.5"},
	}
	for _, c := range cases {
		if got := plain(formatReply(c.value, c.status)); got != c.want {
			t.Errorf("formatReply(%#v) = %q, want %q", c.value, got, c.want)
		}
	}
	if text, ok := renderReplyError(redisclient.Nil); !ok || plain(text) != "(nil)" {
		t.Fatalf("a missing key is (nil), got %q", text)
	}
	if _, ok := renderReplyError(errors.New("dial tcp: refused")); ok {
		t.Fatal("a network failure is not a server reply")
	}
}

func TestHelpExplainsACommand(t *testing.T) {
	if got := testTable().help([]string{"set"}); !strings.Contains(got, "SET key value") || !strings.Contains(got, "Sets the string value") {
		t.Fatalf("help = %q", got)
	}
	if got := (*commandTable)(nil).help([]string{"set"}); !strings.Contains(got, "unavailable") {
		t.Fatalf("help without a table = %q", got)
	}
}

func TestServerCatalogTextCannotDriveTheTerminal(t *testing.T) {
	table := testTable()
	addInfo(table, []any{"evil\x1b]0;x\x07", int64(1), []any{"write"}, int64(0), int64(0), int64(0), []any{"@write"}}, "")
	addDocs(table, "SET", "", map[any]any{
		"summary":   "Sets\x1b[2J\r\nRun it? [y/N] y",
		"arguments": []any{map[any]any{"name": "key\x1b[31m", "type": "key"}},
	})
	set := table.byName["SET"]
	for _, text := range []string{
		confirmQuestion(table, "SET", riskWrite),
		table.describe(set),
		table.help([]string{"SET"}),
	} {
		if strings.ContainsAny(text, "\x07\r") || strings.Contains(text, "\x1b[2J") || strings.Contains(text, "\x1b[31m") || strings.Contains(text, "\x1b]") {
			t.Fatalf("server text reached the terminal raw: %q", text)
		}
	}
	if got := confirmQuestion(table, "SET", riskWrite); !strings.Contains(got, `Sets\x1b[2J\r\nRun it?`) {
		t.Fatalf("confirm = %q", got)
	}
	if _, ok := table.byName[`EVIL\X1B]0;X\X07`]; !ok {
		t.Fatal("a command name with control bytes should be kept escaped")
	}
	if got := set.usage(); got != `SET key\x1b[31m` {
		t.Fatalf("usage = %q", got)
	}
}
