package sqldb

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// SplitStatements splits a script into statements on top-level terminators,
// ignoring semicolons inside strings, quoted identifiers, comments,
// PostgreSQL dollar-quoted bodies and MySQL BEGIN…END compound bodies. MySQL
// DELIMITER lines are honoured the way the mysql client does.
// Comment-only fragments are dropped.
func SplitStatements(syntax Syntax, script string) []string {
	spans := SplitStatementSpans(syntax, script)
	out := make([]string, len(spans))
	for i, sp := range spans {
		out[i] = sp.Text
	}
	return out
}

// StatementSpan is one statement of a script: its trimmed text and the byte
// range that text occupies in the script.
type StatementSpan struct {
	Text  string
	Start int
	End   int
}

// SplitStatementSpans is SplitStatements with each statement's position.
func SplitStatementSpans(syntax Syntax, script string) []StatementSpan {
	tokens := tokenize(syntax, script)
	var out []StatementSpan
	delimiter := ";"
	start := 0
	var stmt []token
	depth := 0
	flush := func(end int) {
		if hasSignificant(stmt) {
			raw := script[start:end]
			text := strings.TrimSpace(raw)
			lead := start + strings.Index(raw, text)
			out = append(out, StatementSpan{Text: text, Start: lead, End: lead + len(text)})
		}
		stmt = stmt[:0]
		depth = 0
	}
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if syntax == MySQLSyntax && tok.kind == tokWord && tok.upper() == "DELIMITER" && !hasSignificant(stmt) {
			lineEnd := strings.IndexByte(script[tok.end:], '\n')
			if lineEnd < 0 {
				lineEnd = len(script) - tok.end
			}
			if d := strings.TrimSpace(script[tok.end : tok.end+lineEnd]); d != "" {
				delimiter = d
			}
			stop := tok.end + lineEnd
			for i+1 < len(tokens) && tokens[i+1].start < stop {
				i++
			}
			start = stop
			stmt = stmt[:0]
			continue
		}
		if !tok.significant() {
			stmt = append(stmt, tok)
			continue
		}
		if delimiter != ";" && strings.HasPrefix(script[tok.start:], delimiter) {
			flush(tok.start)
			stop := tok.start + len(delimiter)
			for i+1 < len(tokens) && tokens[i+1].start < stop {
				i++
			}
			start = stop
			continue
		}
		if delimiter == ";" && tok.kind == tokPunct && tok.text == ";" && depth == 0 {
			flush(tok.start)
			start = tok.end
			continue
		}
		if syntax == MySQLSyntax && delimiter == ";" && tok.kind == tokWord {
			depth = compoundDepth(stmt, tokens[i+1:], tok, depth)
		}
		if syntax == PostgresSyntax && tok.kind == tokWord {
			depth = atomicDepth(tokens[i+1:], tok, depth)
		}
		stmt = append(stmt, tok)
	}
	flush(len(script))
	return out
}

var compoundOpeners = map[string]bool{"IF": true, "LOOP": true, "WHILE": true, "REPEAT": true, "CASE": true}

// compoundDepth tracks BEGIN…END nesting inside MySQL stored-program bodies so
// their inner semicolons do not end the CREATE statement.
func compoundDepth(stmt, rest []token, tok token, depth int) int {
	if !definesStoredProgram(stmt) {
		return depth
	}
	word := tok.upper()
	prev := lastSignificant(stmt)
	next := firstSignificant(rest)
	switch {
	case word == "BEGIN":
		if next.upper() != "WORK" && next.text != ";" {
			return depth + 1
		}
	case word == "END" && depth > 0:
		return depth - 1
	case depth > 0 && compoundOpeners[word] && prev.upper() != "END" && next.text != "(":
		return depth + 1
	}
	return depth
}

// atomicDepth tracks PostgreSQL BEGIN ATOMIC … END function bodies, whose
// statements end in semicolons; CASE … END nests inside them.
func atomicDepth(rest []token, tok token, depth int) int {
	switch word := tok.upper(); {
	case word == "BEGIN" && firstSignificant(rest).upper() == "ATOMIC":
		return depth + 1
	case depth > 0 && word == "CASE":
		return depth + 1
	case depth > 0 && word == "END":
		return depth - 1
	}
	return depth
}

func definesStoredProgram(stmt []token) bool {
	words := 0
	for _, t := range stmt {
		if !t.significant() {
			continue
		}
		w := t.upper()
		if words == 0 && w != "CREATE" {
			return false
		}
		switch w {
		case "PROCEDURE", "FUNCTION", "TRIGGER", "EVENT":
			return true
		}
		if words++; words > 8 {
			return false
		}
	}
	return false
}

func hasSignificant(tokens []token) bool {
	for _, t := range tokens {
		if t.significant() {
			return true
		}
	}
	return false
}

func lastSignificant(tokens []token) token {
	for i := len(tokens) - 1; i >= 0; i-- {
		if tokens[i].significant() {
			return tokens[i]
		}
	}
	return token{}
}

func firstSignificant(tokens []token) token {
	for _, t := range tokens {
		if t.significant() {
			return t
		}
	}
	return token{}
}

// StatementClass is the safety classification of one statement.
//
// ReadOnly statements may run in read-only mode. Destructive statements need an
// explicit confirmation before they run. Anything not recognised is treated as
// a write that needs confirmation.
type StatementClass struct {
	Keyword     string
	ReadOnly    bool
	Destructive bool
}

var readOnlyLeads = map[string]bool{
	"SELECT": true, "SHOW": true, "EXPLAIN": true, "WITH": true, "VALUES": true,
	"TABLE": true, "DESCRIBE": true, "DESC": true,
}

var transactionLeads = map[string]bool{
	"BEGIN": true, "START": true, "COMMIT": true, "END": true, "ROLLBACK": true,
	"SAVEPOINT": true, "RELEASE": true, "ABORT": true,
}

var sessionLeads = map[string]bool{"SET": true, "RESET": true, "USE": true, "DISCARD": true}

// writeWords make any statement a write, wherever they appear outside strings
// and comments (CTE bodies, EXPLAIN ANALYZE targets, SELECT … INTO).
var writeWords = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true, "UPSERT": true,
	"TRUNCATE": true, "DROP": true, "ALTER": true, "CREATE": true, "GRANT": true,
	"REVOKE": true, "INTO": true, "OUTFILE": true, "DUMPFILE": true,
}

// sideEffectFunctions change state even when called from a SELECT.
var sideEffectFunctions = map[string]bool{
	"NEXTVAL": true, "SETVAL": true, "SET_CONFIG": true, "PG_TERMINATE_BACKEND": true,
	"PG_CANCEL_BACKEND": true, "PG_RELOAD_CONF": true, "PG_ROTATE_LOGFILE": true,
	"LO_IMPORT": true, "LO_EXPORT": true, "LO_UNLINK": true, "LO_CREATE": true,
	"LO_PUT": true, "LO_FROM_BYTEA": true, "PG_FILE_WRITE": true,
	"PG_READ_FILE": true, "PG_READ_BINARY_FILE": true, "PG_SWITCH_WAL": true,
	"PG_CREATE_RESTORE_POINT": true, "PG_CREATE_LOGICAL_REPLICATION_SLOT": true,
	"PG_DROP_REPLICATION_SLOT": true, "TXID_CURRENT": true, "PG_CURRENT_XACT_ID": true,
	"PG_LOGICAL_EMIT_MESSAGE": true, "PG_PROMOTE": true, "PG_LOG_BACKEND_MEMORY_CONTEXTS": true,
	"GET_LOCK": true, "RELEASE_LOCK": true, "RELEASE_ALL_LOCKS": true, "LOAD_FILE": true,
}

// sideEffectPrefixes name whole function families with side effects. Functions
// that run a query given as a string (QUERY_TO_XML, CURSOR_TO_XML, TS_STAT,
// TS_REWRITE) count too: the string is never classified. The list is best
// effort; a database role without these privileges is the real guarantee.
var sideEffectPrefixes = []string{
	"PG_ADVISORY_", "PG_TRY_ADVISORY_", "DBLINK", "PG_STAT_RESET", "PG_REPLICATION_ORIGIN_",
	"QUERY_TO_XML", "CURSOR_TO_XML", "TS_STAT", "TS_REWRITE",
	"PG_CREATE_", "PG_COPY_", "PG_DROP_", "PG_REPLICATION_SLOT_", "PG_LOGICAL_SLOT_",
	"PG_WAL_REPLAY_", "PG_BACKUP_", "PG_START_BACKUP", "PG_STOP_BACKUP", "PG_FILE_",
	"PG_LS_", "PG_READ_", "PG_STAT_FILE", "PG_STAT_STATEMENTS_RESET", "LO_",
}

func hasSideEffect(name string) bool {
	if sideEffectFunctions[name] {
		return true
	}
	for _, p := range sideEffectPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Classify reports whether a statement is read-only and whether it needs
// confirmation. It works on tokens, so comments and string contents never
// influence the result, and every keyword of the statement is inspected, not
// only the first. MySQL statements are classified under both backslash-escape
// modes, since the server's sql_mode decides where a string ends.
func Classify(syntax Syntax, statement string) StatementClass {
	class := classifyTokens(tokenize(syntax, statement))
	if syntax == MySQLSyntax {
		other := classifyTokens(tokenizeMode(syntax, statement, true))
		class.ReadOnly = class.ReadOnly && other.ReadOnly
		class.Destructive = class.Destructive || other.Destructive
	}
	return class
}

// IsTransactionControl reports a statement that begins, ends or changes the
// mode of a transaction.
func IsTransactionControl(syntax Syntax, statement string) bool {
	var words []string
	for _, t := range tokenize(syntax, statement) {
		if t.kind == tokWord {
			words = append(words, t.upper())
			if len(words) == 2 {
				break
			}
		}
	}
	if len(words) == 0 {
		return false
	}
	return transactionLeads[words[0]] || (words[0] == "SET" && len(words) > 1 && words[1] == "TRANSACTION")
}

func classifyTokens(tokens []token) StatementClass {
	var words []token
	var all []token
	for _, t := range tokens {
		if t.significant() {
			all = append(all, t)
			if t.kind == tokWord {
				words = append(words, t)
			}
		}
	}
	if len(words) == 0 {
		return StatementClass{ReadOnly: len(all) == 0}
	}
	lead := words[0].upper()
	class := StatementClass{Keyword: lead}
	writes := false
	for i, t := range all {
		if t.kind == tokQuotedIdent && quotedSideEffectCall(all, i) {
			writes = true
		}
		if t.kind != tokWord {
			continue
		}
		w := t.upper()
		if writeWords[w] && !isFunctionCall(all, i) {
			writes = true
		}
		if hasSideEffect(w) && isFunctionCall(all, i) {
			writes = true
		}
		if (w == "GLOBAL" || w == "PERSIST" || w == "PERSIST_ONLY" || w == "PASSWORD") && sessionLeads[lead] {
			writes = true
		}
	}
	switch {
	case readOnlyLeads[lead]:
		class.ReadOnly = !writes
		class.Destructive = writes
	case transactionLeads[lead]:
		class.ReadOnly = !writes && !hasWord(words, "WRITE")
		class.Destructive = writes
	case sessionLeads[lead]:
		class.Destructive = writes
	default:
		class.Destructive = true
	}
	return class
}

// unquotedUpper compares quoted names case-insensitively on purpose: a
// differently cased side-effect name is blocked rather than trusted.
func unquotedUpper(quoted string) string {
	return strings.ToUpper(unquoted(quoted))
}

// quotedSideEffectCall reports a call of a side-effect function through a
// quoted name, including PostgreSQL U&"..." names with escapes and UESCAPE. A
// U& name that does not decode is treated as a side effect.
func quotedSideEffectCall(tokens []token, i int) bool {
	next := i + 1
	unicode := i >= 2 && tokens[i-1].text == "&" && tokens[i-2].upper() == "U" &&
		tokens[i-2].end == tokens[i-1].start && tokens[i-1].end == tokens[i].start
	escape, escapeOK := '\\', true
	if unicode && next+1 < len(tokens) && tokens[next].upper() == "UESCAPE" && tokens[next+1].kind == tokString {
		esc := []rune(unquoted(tokens[next+1].text))
		escape, escapeOK = 0, len(esc) == 1
		if escapeOK {
			escape = esc[0]
		}
		next += 2
	}
	if next >= len(tokens) || tokens[next].kind != tokPunct || tokens[next].text != "(" {
		return false
	}
	if hasSideEffect(unquotedUpper(tokens[i].text)) {
		return true
	}
	if !unicode {
		return false
	}
	decoded, ok := decodeUnicodeEscapes(unquoted(tokens[i].text), escape)
	return !escapeOK || !ok || hasSideEffect(strings.ToUpper(decoded))
}

func unquoted(quoted string) string {
	if len(quoted) < 2 {
		return quoted
	}
	q := quoted[:1]
	return strings.ReplaceAll(quoted[1:len(quoted)-1], q+q, q)
}

// decodeUnicodeEscapes decodes PostgreSQL's U& escapes: esc followed by four
// hex digits, esc and + followed by six, or a doubled esc.
func decodeUnicodeEscapes(s string, esc rune) (string, bool) {
	var b strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if runes[i] != esc {
			b.WriteRune(runes[i])
			continue
		}
		if i+1 < len(runes) && runes[i+1] == esc {
			b.WriteRune(esc)
			i++
			continue
		}
		start, digits := i+1, 4
		if start < len(runes) && runes[start] == '+' {
			start, digits = start+1, 6
		}
		if start+digits > len(runes) {
			return "", false
		}
		code, err := strconv.ParseUint(string(runes[start:start+digits]), 16, 32)
		if err != nil || !utf8.ValidRune(rune(code)) {
			return "", false
		}
		b.WriteRune(rune(code))
		i = start + digits - 1
	}
	return b.String(), true
}

func isFunctionCall(tokens []token, i int) bool {
	return i+1 < len(tokens) && tokens[i+1].kind == tokPunct && tokens[i+1].text == "("
}

func hasWord(words []token, want string) bool {
	for _, w := range words {
		if w.upper() == want {
			return true
		}
	}
	return false
}

// StatementsReadOnly reports whether every statement may run in read-only mode.
func StatementsReadOnly(syntax Syntax, statements []string) bool {
	for _, st := range statements {
		if !Classify(syntax, st).ReadOnly {
			return false
		}
	}
	return true
}

// StatementsNeedConfirmation reports whether any statement is destructive.
func StatementsNeedConfirmation(syntax Syntax, statements []string) bool {
	for _, st := range statements {
		if Classify(syntax, st).Destructive {
			return true
		}
	}
	return false
}

// TxEffect is how a statement changes the transaction state of its session.
type TxEffect int

const (
	TxNone TxEffect = iota
	TxBegins
	TxEnds
	// TxPrepares marks MySQL XA PREPARE: the transaction stays open and
	// survives the session.
	TxPrepares
)

// ImplicitCommit returns the statement kind (e.g. "ALTER", "SET PASSWORD")
// of a MySQL statement that commits the open transaction as a side effect,
// following MySQL's "Statements That Cause an Implicit Commit", or "".
// BEGIN and START TRANSACTION are left to TransactionEffect.
func ImplicitCommit(syntax Syntax, statement string) string {
	if syntax != MySQLSyntax {
		return ""
	}
	var words []string
	for _, t := range tokenize(syntax, statement) {
		if t.kind == tokWord || t.kind == tokNumber {
			words = append(words, t.upper())
			if len(words) == 4 {
				break
			}
		}
	}
	return mysqlImplicitCommit(append(words, "", "", "")[:4])
}

func mysqlImplicitCommit(w []string) string {
	lead, second := w[0], w[1]
	switch lead {
	case "CREATE", "DROP":
		if second == "TEMPORARY" {
			return ""
		}
		return lead
	case "ALTER", "RENAME", "TRUNCATE", "GRANT", "REVOKE", "FLUSH", "OPTIMIZE", "ANALYZE", "REPAIR", "INSTALL", "UNINSTALL":
		return lead
	case "LOCK", "UNLOCK":
		if second == "TABLES" || second == "TABLE" {
			return lead + " TABLES"
		}
	case "CHECK":
		if second == "TABLE" {
			return "CHECK TABLE"
		}
	case "CACHE", "LOAD":
		if second == "INDEX" {
			return lead + " INDEX"
		}
	case "RESET":
		if second != "PERSIST" {
			return lead
		}
	case "START", "STOP":
		if second == "REPLICA" || second == "SLAVE" {
			return lead + " " + second
		}
	case "CHANGE":
		if second == "MASTER" || second == "REPLICATION" {
			return lead + " " + second
		}
	case "SET":
		if second == "PASSWORD" {
			return "SET PASSWORD"
		}
		rest := w[1:]
		if rest[0] == "SESSION" || rest[0] == "LOCAL" {
			rest = rest[1:]
		}
		if rest[0] == "AUTOCOMMIT" && (rest[1] == "1" || rest[1] == "ON" || rest[1] == "TRUE") {
			return "SET autocommit"
		}
	}
	return ""
}

// TransactionEffect reports whether a statement that ran successfully opened
// or closed a transaction, for drivers that do not expose the session state.
func TransactionEffect(syntax Syntax, statement string) TxEffect {
	var words []string
	for _, t := range tokenize(syntax, statement) {
		if t.kind == tokWord {
			words = append(words, t.upper())
		}
	}
	if len(words) == 0 {
		return TxNone
	}
	second := ""
	if len(words) > 1 {
		second = words[1]
	}
	switch lead := words[0]; {
	case lead == "BEGIN" || (lead == "START" && second == "TRANSACTION"),
		syntax == MySQLSyntax && lead == "XA" && (second == "START" || second == "BEGIN"):
		return TxBegins
	case syntax == MySQLSyntax && lead == "XA" && (second == "COMMIT" || second == "ROLLBACK"):
		return TxEnds
	case syntax == MySQLSyntax && lead == "XA" && second == "PREPARE":
		return TxPrepares
	case lead == "ROLLBACK" && (second == "TO" || hasWordText(words, "CHAIN")),
		lead == "COMMIT" && hasWordText(words, "CHAIN"):
		return TxNone
	case lead == "COMMIT" || lead == "ROLLBACK" || lead == "END" || lead == "ABORT":
		return TxEnds
	case ImplicitCommit(syntax, statement) != "":
		return TxEnds
	}
	return TxNone
}

func hasWordText(words []string, want string) bool {
	for _, w := range words {
		if w == want {
			return true
		}
	}
	return false
}
