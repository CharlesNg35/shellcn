package redis

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	redisclient "github.com/redis/go-redis/v9"
)

// commandSpec is what the console knows about one command or subcommand
// ("CLIENT LIST"), from the server's own COMMAND and COMMAND DOCS.
type commandSpec struct {
	name       string
	summary    string
	since      string
	complexity string
	syntax     string
	write      bool
	readOnly   bool
	admin      bool
	dangerous  bool
	container  bool
}

// usage is the command's syntax line, e.g. "SET key value [NX | XX] ...".
func (c *commandSpec) usage() string {
	if c.syntax == "" {
		return c.name
	}
	return c.name + " " + c.syntax
}

type commandTable struct {
	byName map[string]*commandSpec
	names  []string

	// aliases maps a command renamed with rename-command to the name Redis
	// lists it under in COMMAND, learned with COMMAND INFO on first use.
	mu      sync.Mutex
	aliases map[string]string
}

// canonical is the name COMMAND lists a typed command under.
func (t *commandTable) canonical(name string) string {
	name = strings.ToUpper(name)
	if t == nil {
		return name
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if alias, ok := t.aliases[name]; ok {
		return alias
	}
	return name
}

// resolve learns what an unlisted command is: Redis answers COMMAND INFO for
// a renamed command with the entry of its original.
func (t *commandTable) resolve(ctx context.Context, client *redisclient.Client, name string) {
	name = strings.ToUpper(name)
	if t == nil || t.byName[t.canonical(name)] != nil {
		return
	}
	raw, err := client.Do(ctx, "COMMAND", "INFO", name).Result()
	if err != nil {
		return
	}
	entries := list(raw)
	if len(entries) == 0 {
		return
	}
	fields := list(entries[0])
	if len(fields) == 0 {
		return
	}
	original := strings.ToUpper(fmt.Sprint(fields[0]))
	if original == name || t.byName[original] == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.aliases == nil {
		t.aliases = map[string]string{}
	}
	t.aliases[name] = original
}

func (t *commandTable) lookup(args []string) *commandSpec {
	if t == nil || len(args) == 0 {
		return nil
	}
	name := t.canonical(args[0])
	if len(args) > 1 {
		if sub, ok := t.byName[name+" "+strings.ToUpper(args[1])]; ok {
			return sub
		}
	}
	return t.byName[name]
}

const commandTableRetry = time.Minute

// commandCache loads the server's command table once per session; a server
// that refuses COMMAND (old or restricted) is asked again after a minute.
type commandCache struct {
	mu       sync.Mutex
	table    *commandTable
	failedAt time.Time
}

func (c *commandCache) get(ctx context.Context, client *redisclient.Client) *commandTable {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.table != nil || (!c.failedAt.IsZero() && time.Since(c.failedAt) < commandTableRetry) {
		return c.table
	}
	table, err := loadCommandTable(ctx, client)
	if err != nil {
		c.failedAt = time.Now()
		return nil
	}
	c.table = table
	return table
}

func loadCommandTable(ctx context.Context, client *redisclient.Client) (*commandTable, error) {
	raw, err := client.Do(ctx, "COMMAND").Result()
	if err != nil {
		return nil, err
	}
	docs, err := client.Do(ctx, "COMMAND", "DOCS").Result()
	if err != nil {
		docs = nil
	}
	return buildCommandTable(raw, docs)
}

// buildCommandTable reads COMMAND and COMMAND DOCS replies, RESP2 or RESP3.
func buildCommandTable(command, docs any) (*commandTable, error) {
	t := &commandTable{byName: map[string]*commandSpec{}}
	for _, entry := range list(command) {
		addInfo(t, entry, "")
	}
	if len(t.byName) == 0 {
		return nil, fmt.Errorf("COMMAND returned no commands")
	}
	for _, kv := range pairs(docs) {
		addDocs(t, strings.ToUpper(serverText(kv[0])), "", kv[1])
	}
	for name := range t.byName {
		t.names = append(t.names, name)
	}
	sort.Strings(t.names)
	return t, nil
}

// addInfo reads one COMMAND entry: name, arity, flags, first/last key, step,
// ACL categories, tips, key specs, subcommands (Redis 7 adds the last four).
func addInfo(t *commandTable, raw any, parent string) {
	fields := list(raw)
	if len(fields) < 3 {
		return
	}
	name := strings.ToUpper(serverText(fields[0]))
	if parent != "" {
		name = parent + " " + strings.TrimPrefix(name, parent+"|")
	}
	spec := &commandSpec{name: name}
	for _, f := range list(fields[2]) {
		switch strings.ToLower(fmt.Sprint(f)) {
		case "write", "may_replicate":
			spec.write = true
		case "readonly":
			spec.readOnly = true
		case "admin":
			spec.admin = true
		}
	}
	if len(fields) > 6 {
		for _, c := range list(fields[6]) {
			if strings.EqualFold(fmt.Sprint(c), "@dangerous") {
				spec.dangerous = true
			}
		}
	}
	t.byName[name] = spec
	if len(fields) > 9 && parent == "" {
		subs := list(fields[9])
		spec.container = len(subs) > 0
		for _, sub := range subs {
			addInfo(t, sub, name)
		}
	}
}

func addDocs(t *commandTable, name, parent string, raw any) {
	full := name
	if parent != "" {
		full = parent + " " + strings.ToUpper(strings.TrimPrefix(strings.ToLower(name), strings.ToLower(parent)+"|"))
	}
	spec, ok := t.byName[full]
	if !ok {
		return
	}
	for _, kv := range pairs(raw) {
		switch fmt.Sprint(kv[0]) {
		case "summary":
			spec.summary = serverText(kv[1])
		case "since":
			spec.since = serverText(kv[1])
		case "complexity":
			spec.complexity = serverText(kv[1])
		case "arguments":
			spec.syntax = argsSyntax(list(kv[1]), " ")
		case "subcommands":
			spec.container = true
			for _, sub := range pairs(kv[1]) {
				addDocs(t, strings.ToUpper(serverText(sub[0])), full, sub[1])
			}
		}
	}
}

// serverText is text the server's command catalog supplies (names, summaries,
// argument names). It reaches the terminal in confirmation prompts, hints and
// HELP, so it is escaped like a reply and cannot drive the terminal.
func serverText(v any) string {
	return escapeReply(fmt.Sprint(v), false)
}

// pairs reads a RESP3 map or a RESP2 flat key/value array.
func pairs(v any) [][2]any {
	switch m := v.(type) {
	case map[any]any:
		out := make([][2]any, 0, len(m))
		for k, item := range m {
			out = append(out, [2]any{k, item})
		}
		return out
	case map[string]any:
		out := make([][2]any, 0, len(m))
		for k, item := range m {
			out = append(out, [2]any{k, item})
		}
		return out
	case []any:
		out := make([][2]any, 0, len(m)/2)
		for i := 0; i+1 < len(m); i += 2 {
			out = append(out, [2]any{m[i], m[i+1]})
		}
		return out
	}
	return nil
}

func list(v any) []any {
	items, _ := v.([]any)
	return items
}

// argsSyntax renders COMMAND DOCS arguments the way the Redis docs do:
// [optional], a | b, name [name ...].
func argsSyntax(args []any, sep string) string {
	parts := make([]string, 0, len(args))
	for _, raw := range args {
		if text := argSyntax(raw); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, sep)
}

func argSyntax(raw any) string {
	var name, typ, token, display string
	var flags []string
	var children []any
	for _, kv := range pairs(raw) {
		switch fmt.Sprint(kv[0]) {
		case "name":
			name = serverText(kv[1])
		case "type":
			typ = fmt.Sprint(kv[1])
		case "token":
			token = serverText(kv[1])
		case "display_text":
			display = serverText(kv[1])
		case "flags":
			for _, f := range list(kv[1]) {
				flags = append(flags, fmt.Sprint(f))
			}
		case "arguments":
			children = list(kv[1])
		}
	}
	label := display
	if label == "" {
		label = name
	}
	var text string
	switch typ {
	case "pure-token":
		text = token
	case "oneof":
		text = argsSyntax(children, " | ")
	case "block":
		text = argsSyntax(children, " ")
	default:
		text = label
	}
	if token != "" && typ != "pure-token" {
		text = token + " " + text
	}
	has := func(f string) bool {
		for _, x := range flags {
			if x == f {
				return true
			}
		}
		return false
	}
	if has("multiple") || has("multiple_token") {
		text = text + " [" + text + " ...]"
	}
	if has("optional") {
		return "[" + text + "]"
	}
	if typ == "oneof" && strings.Contains(text, " | ") {
		return "<" + text + ">"
	}
	return text
}

// completeLine extends the command name under the cursor. It returns the new
// line and, when the name is complete or ambiguous, the text to show above it
// (candidates, or the command's syntax).
func (t *commandTable) completeLine(line string, pos int) (string, int, string) {
	if t == nil || pos != len(line) {
		return line, pos, ""
	}
	words := strings.Fields(line)
	trailing := strings.HasSuffix(line, " ")
	if len(words) == 0 {
		return line, pos, ""
	}
	if len(words) == 1 && !trailing {
		return t.completeWord(line, words[0], "", t.names)
	}
	head := strings.ToUpper(words[0])
	if spec := t.byName[head]; spec != nil && spec.container && (len(words) == 1 || (len(words) == 2 && !trailing)) {
		prefix := ""
		if len(words) == 2 {
			prefix = words[1]
		}
		var subs []string
		for _, name := range t.names {
			if strings.HasPrefix(name, head+" ") {
				subs = append(subs, strings.TrimPrefix(name, head+" "))
			}
		}
		base := strings.TrimSuffix(line, prefix)
		return t.completeWord(base, prefix, head+" ", subs)
	}
	if spec := t.lookup(words); spec != nil {
		return line, pos, t.describe(spec)
	}
	return line, pos, ""
}

func (t *commandTable) completeWord(line, word, scope string, names []string) (string, int, string) {
	upper := strings.ToUpper(word)
	var matches []string
	for _, n := range names {
		if strings.HasPrefix(n, upper) && !strings.Contains(n, " ") {
			matches = append(matches, n)
		}
	}
	switch len(matches) {
	case 0:
		return line, len(line), ""
	case 1:
		out := strings.TrimSuffix(line, word) + matches[0] + " "
		hint := ""
		if spec := t.byName[scope+matches[0]]; spec != nil {
			hint = t.describe(spec)
		}
		return out, len(out), hint
	}
	common := matches[0]
	for _, m := range matches[1:] {
		for !strings.HasPrefix(m, common) {
			common = common[:len(common)-1]
		}
	}
	if len(common) > len(upper) {
		out := strings.TrimSuffix(line, word) + common
		return out, len(out), ""
	}
	return line, len(line), columns(matches, 4)
}

func (t *commandTable) describe(spec *commandSpec) string {
	var b strings.Builder
	b.WriteString(spec.usage())
	if spec.summary != "" {
		b.WriteString("\n" + dim(spec.summary))
	}
	if spec.container {
		var subs []string
		for _, n := range t.names {
			if strings.HasPrefix(n, spec.name+" ") {
				subs = append(subs, strings.TrimPrefix(n, spec.name+" "))
			}
		}
		if len(subs) > 0 {
			b.WriteString("\n" + dim("Subcommands: "+strings.Join(subs, ", ")))
		}
	}
	return b.String()
}

// help answers the console's HELP: one command's syntax and notes, or how
// to get them.
func (t *commandTable) help(args []string) string {
	if t == nil {
		return "Command help is unavailable: the server does not answer COMMAND."
	}
	if len(args) == 0 {
		return "HELP <command> shows a command's syntax. Press Tab to complete a command, or after it to see its syntax."
	}
	spec := t.lookup(args)
	if spec == nil {
		return fmt.Sprintf("Unknown command %q.", strings.Join(args, " "))
	}
	out := t.describe(spec)
	if spec.since != "" {
		out += "\n" + dim("Since: "+spec.since)
	}
	if spec.complexity != "" {
		out += "\n" + dim("Complexity: "+spec.complexity)
	}
	return out
}

func columns(items []string, per int) string {
	width := 0
	for _, s := range items {
		width = max(width, len(s))
	}
	var b strings.Builder
	for i, s := range items {
		if i > 0 && i%per == 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%-*s", width+2, s)
	}
	return strings.TrimRight(b.String(), " ")
}

// commandRisk is how the console treats a command before running it.
type commandRisk int

const (
	riskRead commandRisk = iota
	riskWrite
	// riskDangerous commands can wipe data or take the server down
	// (FLUSHALL, SHUTDOWN, DEBUG, CONFIG SET): always confirmed.
	riskDangerous
)

// dangerousCommands wipe data, drop clients or change how the server runs.
var dangerousCommands = map[string]bool{
	"FLUSHALL": true, "FLUSHDB": true, "SWAPDB": true, "SHUTDOWN": true, "DEBUG": true,
	"CONFIG SET": true, "CONFIG RESETSTAT": true, "CONFIG REWRITE": true,
	"CLIENT KILL": true, "CLIENT PAUSE": true, "SCRIPT FLUSH": true,
	"FUNCTION FLUSH": true, "FUNCTION DELETE": true, "FUNCTION RESTORE": true,
	"REPLICAOF": true, "SLAVEOF": true, "FAILOVER": true, "MIGRATE": true,
	"MODULE LOAD": true, "MODULE LOADEX": true, "MODULE UNLOAD": true,
	"ACL SETUSER": true, "ACL DELUSER": true, "ACL LOAD": true,
	"CLUSTER RESET": true, "CLUSTER FAILOVER": true, "CLUSTER FORGET": true,
}

// inspectionCommands have no readonly flag in COMMAND yet only report state,
// so read-only mode allows them. They match the typed name, as Redis 6 lists
// no subcommands. Anything else without the flag, scripts and functions
// included (EVAL can write, only EVAL_RO is flagged), counts as a write:
// unknown means refused, not allowed. CONFIG GET replies have their secret
// parameters redacted.
//
//nolint:dupl // a lookup table, alike in shape only to the tests' case tables
var inspectionCommands = map[string]bool{
	"PING": true, "ECHO": true, "INFO": true, "TIME": true, "LASTSAVE": true, "ROLE": true,
	"COMMAND": true, "CONFIG GET": true,
	"CLIENT LIST": true, "CLIENT INFO": true, "CLIENT ID": true, "CLIENT GETNAME": true,
	"CLIENT GETREDIR": true, "CLIENT TRACKINGINFO": true,
	"PUBSUB CHANNELS": true, "PUBSUB NUMSUB": true, "PUBSUB NUMPAT": true,
	"PUBSUB SHARDCHANNELS": true, "PUBSUB SHARDNUMSUB": true,
	"SLOWLOG GET": true, "SLOWLOG LEN": true,
	"LATENCY LATEST": true, "LATENCY HISTORY": true, "LATENCY DOCTOR": true,
	"LATENCY GRAPH": true, "LATENCY HISTOGRAM": true,
	"MEMORY USAGE": true, "MEMORY STATS": true, "MEMORY DOCTOR": true,
	"OBJECT ENCODING": true, "OBJECT IDLETIME": true, "OBJECT FREQ": true, "OBJECT REFCOUNT": true,
}

// specName is the command as typed, with its subcommand when it has one.
func specName(t *commandTable, args []string) string {
	if len(args) == 0 {
		return ""
	}
	name := strings.ToUpper(args[0])
	if spec := t.lookup(args); spec != nil && strings.Contains(spec.name, " ") {
		return name + " " + strings.ToUpper(args[1])
	}
	return name
}

// plainWrites are commands that change a key or two and nothing more: the
// writes the console knows without the server's command table. Without it, a
// command neither here nor among the reads gets the typed confirmation, since
// it may be a dangerous one under another name.
var plainWrites = map[string]bool{
	"SET": true, "SETEX": true, "PSETEX": true, "SETNX": true, "MSET": true, "MSETNX": true,
	"GETSET": true, "GETDEL": true, "GETEX": true, "APPEND": true, "SETRANGE": true,
	"INCR": true, "INCRBY": true, "INCRBYFLOAT": true, "DECR": true, "DECRBY": true,
	"DEL": true, "UNLINK": true, "EXPIRE": true, "PEXPIRE": true, "EXPIREAT": true,
	"PEXPIREAT": true, "PERSIST": true, "RENAME": true, "RENAMENX": true, "COPY": true,
	"HSET": true, "HMSET": true, "HSETNX": true, "HDEL": true, "HINCRBY": true, "HINCRBYFLOAT": true,
	"LPUSH": true, "RPUSH": true, "LPUSHX": true, "RPUSHX": true, "LPOP": true, "RPOP": true,
	"LSET": true, "LREM": true, "LTRIM": true, "LINSERT": true, "LMOVE": true, "RPOPLPUSH": true,
	"SADD": true, "SREM": true, "SPOP": true, "SMOVE": true,
	"ZADD": true, "ZREM": true, "ZINCRBY": true, "ZPOPMIN": true, "ZPOPMAX": true,
	"XADD": true, "XDEL": true, "XTRIM": true, "XACK": true, "PFADD": true, "SETBIT": true,
	"PUBLISH": true, "MULTI": true, "EXEC": true, "DISCARD": true, "WATCH": true, "UNWATCH": true,
}

// classifyCommand fails closed: a read is a command Redis flags readonly or
// one of the inspection commands; any other is a write, and a write in the
// @dangerous category, or on the list above, is dangerous. Names are resolved
// through rename-command aliases, so a renamed FLUSHDB is still dangerous; a
// command the server's table cannot place (renamed past COMMAND, unknown, or
// no table at all) is treated as dangerous too.
func classifyCommand(t *commandTable, args []string) commandRisk {
	if len(args) == 0 {
		return riskRead
	}
	root := t.canonical(args[0])
	full := root
	if len(args) > 1 {
		full = root + " " + strings.ToUpper(args[1])
	}
	if dangerousCommands[full] || dangerousCommands[root] {
		return riskDangerous
	}
	if inspectionCommands[full] || inspectionCommands[root] || strings.HasSuffix(full, " HELP") {
		return riskRead
	}
	if t == nil {
		switch {
		case isReadOnlyCommand(append([]string{root}, args[1:]...)):
			return riskRead
		case plainWrites[root]:
			return riskWrite
		}
		return riskDangerous
	}
	spec := t.lookup(args)
	switch {
	case spec == nil:
		return riskDangerous
	case spec.readOnly && !spec.write && !spec.admin:
		return riskRead
	case spec.dangerous:
		return riskDangerous
	}
	return riskWrite
}

// resolved reports whether the console knows what command args name.
func (t *commandTable) resolved(args []string) bool {
	if t == nil {
		root := strings.ToUpper(args[0])
		return isReadOnlyCommand(args) || plainWrites[root] || inspectionCommands[root] ||
			len(args) > 1 && inspectionCommands[root+" "+strings.ToUpper(args[1])] || dangerousCommands[root]
	}
	return t.lookup(args) != nil
}
