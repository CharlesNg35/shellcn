package plugin

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
)

var (
	// The password of a URL's userinfo, up to the last '@' before the path's
	// query; it may hold an '@' or a '/', which a client should escape but a
	// pasted URL often does not.
	urlPassword = regexp.MustCompile(`(?i)([a-z][a-z0-9+.\-]*://[^\s/?#@:]*):([^\s?#]+)@`)
	// A key=value or "key": value pair in a connection string, DSN, query
	// string, env line or JSON; quoted values (libpq, ADO, JSON) may hold
	// spaces. The key decides (IsSecretKey). An unquoted value never starts
	// with '/', so a URL's scheme is not read as a key, nor with '{' or '[',
	// so the pairs of a nested map are read on their own.
	keyedValue = regexp.MustCompile(`(^|[\s;&?,{(\[]|["'])([A-Za-z_][\w.-]*)(["']?\s*[:=]\s*)('[^']*'|"[^"]*"|[^\s;&,'"})/{\[][^\s;&,'"})]*)`)
	// A command-line flag carrying a secret: --password hunter2, --token=x.
	flagSecret = regexp.MustCompile(`(?i)((?:^|\s)--?(?:password|passwd|passphrase|pass|pwd|secret|token|api-?key|access-?key|auth)(?:\s+|=))('[^']*'|"[^"]*"|[^\s'"]+)`)
	// An HTTP authorization value: "Authorization: Basic …", "Bearer …".
	authHeader = regexp.MustCompile(`(?i)(\bauthorization["']?\s*[:=]\s*["']?(?:(?:bearer|basic|token|digest)\s+)?|\bbearer\s+)([^\s"',;]+)`)
	// Tokens recognisable without a key, by a vendor's prefix: OpenAI and
	// Stripe secret keys, GitHub and Slack tokens, Slack webhook URLs and
	// Telegram bot tokens. The prefix stays readable.
	keylessTokens = []*regexp.Regexp{
		regexp.MustCompile(`\b((?:sk|rk)[-_](?:proj-|live_|test_|ant-)?)[A-Za-z0-9_-]{16,}`),
		regexp.MustCompile(`\b(gh[pousr]_|github_pat_)[A-Za-z0-9_]{20,}`),
		regexp.MustCompile(`\b(xox[abposr]-)[A-Za-z0-9-]{10,}`),
		regexp.MustCompile(`(https://hooks\.slack\.com/(?:services|workflows|triggers)/)[^\s"'<>]+`),
		regexp.MustCompile(`\b(\d{6,12}:)[A-Za-z0-9_-]{30,}`),
	}
	// A PEM private key block, whatever its kind (RSA, EC, OPENSSH, ENCRYPTED).
	pemPrivateKey = regexp.MustCompile(`-----BEGIN ([A-Z0-9 ]*PRIVATE KEY)-----[\s\S]*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`)
)

// MaskSecretValue masks the secrets embedded in a string and keeps the rest
// readable:
//   - a PEM private key block ("-----BEGIN RSA PRIVATE KEY-----" … );
//   - the password of a URL's userinfo ("postgres://app:********@db/prod");
//   - the value of a secret key (IsSecretKey, or a signature) in a
//     connection string, query string, env line or JSON ("Password=********;",
//     "PGPASSWORD=********", "pw=********", "X-Amz-Signature=********");
//   - a secret command-line flag ("--password ********");
//   - an authorization header's credentials ("Bearer ********");
//   - a token known by its vendor prefix ("ghp_********", "sk-********").
//
// A value that is itself a list of pairs (OPTS=password=x, a nested map) has
// its inner secrets masked too.
//
// A user name stays visible, a quoted value keeps its quotes, and masking an
// already masked string changes nothing.
func MaskSecretValue(s string) string {
	s = pemPrivateKey.ReplaceAllString(s, "-----BEGIN ${1}-----"+RedactedValue+"-----END ${1}-----")
	s = urlPassword.ReplaceAllString(s, "${1}:"+RedactedValue+"@")
	s = maskKeyedValues(s, 0)
	s = maskValues(flagSecret, s, 2)
	s = authHeader.ReplaceAllString(s, "${1}"+RedactedValue)
	for _, re := range keylessTokens {
		s = re.ReplaceAllString(s, "${1}"+RedactedValue)
	}
	return s
}

// maxValueDepth bounds how deep pairs nested in values are read.
const maxValueDepth = 3

func maskKeyedValues(s string, depth int) string {
	matches := keyedValue.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		start, end := m[8], m[9]
		value := s[start:end]
		replacement := value
		switch {
		case authScheme(value):
			// "Authorization: Bearer x": the scheme stays, authHeader masks x.
		case IsSecretKey(s[m[4]:m[5]]):
			replacement = maskedValue(value)
		case depth < maxValueDepth && strings.ContainsAny(value, "=:"):
			replacement = maskNested(value, depth+1)
		}
		b.WriteString(s[last:start])
		b.WriteString(replacement)
		last = end
	}
	b.WriteString(s[last:])
	return b.String()
}

// maskNested masks the pairs inside a value (OPTS=password=x), keeping its
// quotes.
func maskNested(value string, depth int) string {
	if quoted(value) {
		return value[:1] + maskKeyedValues(value[1:len(value)-1], depth) + value[len(value)-1:]
	}
	return maskKeyedValues(value, depth)
}

func authScheme(value string) bool {
	switch strings.ToLower(strings.Trim(value, `"'`)) {
	case "bearer", "basic", "token", "digest", "negotiate":
		return true
	}
	return false
}

func quoted(value string) bool {
	return len(value) >= 2 && (value[0] == '\'' || value[0] == '"') && value[len(value)-1] == value[0]
}

func maskedValue(value string) string {
	if quoted(value) {
		return value[:1] + RedactedValue + value[len(value)-1:]
	}
	return RedactedValue
}

// maskValues replaces a submatch group of each match with RedactedValue.
func maskValues(re *regexp.Regexp, s string, group int) string {
	var spans [][]int
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		spans = append(spans, m[2*group:2*group+2])
	}
	return maskSpans(s, spans)
}

// maskSpans replaces each [start, end) span with RedactedValue, keeping the
// quotes of a quoted value.
func maskSpans(s string, spans [][]int) string {
	if len(spans) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, span := range spans {
		start, end := span[0], span[1]
		value := s[start:end]
		b.WriteString(s[last:start])
		b.WriteString(maskedValue(value))
		last = end
	}
	b.WriteString(s[last:])
	return b.String()
}

// ColumnMask lists regular expressions over result column names; a matching
// column's values are masked (api_token, password_hash, session_id). The
// entry SecretKeys stands for IsSecretKey. Use it for query and grid results
// whose columns are known only at run time.
//
// It is display masking, not access control: it keeps secrets out of grids,
// filters, copies and exports, but an ad-hoc query can still read a value
// through an expression (upper(api_token)) or, where a driver does not
// report the source column, an alias. Deny access with database grants.
type ColumnMask []string

// SecretKeys is the ColumnMask entry that masks every IsSecretKey name; a
// connection's own patterns may list it to keep the defaults.
const SecretKeys = "@secret-keys"

// DefaultColumnMask is the mask a connection uses when its configuration
// names none: every IsSecretKey name.
func DefaultColumnMask() ColumnMask {
	return ColumnMask{SecretKeys}
}

// ParseColumnMask reads a comma or newline separated list of patterns, as a
// connection setting holds it; an empty list is DefaultColumnMask. A pattern
// that does not compile is an ErrInvalidInput, so a typo never silently turns
// masking off.
func ParseColumnMask(raw string) (ColumnMask, error) {
	patterns := SplitList(strings.TrimSpace(raw))
	if len(patterns) == 0 {
		return DefaultColumnMask(), nil
	}
	m := ColumnMask(patterns)
	return m, m.Validate()
}

// Validate reports the first pattern that does not compile.
func (m ColumnMask) Validate() error {
	for _, p := range m {
		if p == SecretKeys {
			continue
		}
		if _, err := regexp.Compile(p); err != nil {
			return fmt.Errorf("%w: masked column pattern %q is not a valid regular expression", ErrInvalidInput, p)
		}
	}
	return nil
}

var columnPatterns sync.Map

// Masks reports whether a column's values are masked. A pattern that does not
// compile masks every column, failing closed.
func (m ColumnMask) Masks(column string) bool {
	for _, p := range m {
		if p == SecretKeys {
			if IsSecretKey(column) {
				return true
			}
			continue
		}
		re := compiledColumnPattern(p)
		if re == nil || re.MatchString(column) {
			return true
		}
	}
	return false
}

func compiledColumnPattern(p string) *regexp.Regexp {
	if cached, ok := columnPatterns.Load(p); ok {
		return cached.(*regexp.Regexp)
	}
	re, err := regexp.Compile(p)
	if err != nil {
		re = nil
	}
	columnPatterns.Store(p, re)
	return re
}

// MasksAny reports whether any of the columns is masked, e.g. to keep a table
// whose primary key is itself a secret read-only.
func (m ColumnMask) MasksAny(columns []string) bool {
	for _, c := range columns {
		if m.Masks(c) {
			return true
		}
	}
	return false
}

// MaskRows returns rows with every non-null value of a masked column replaced
// by RedactedValue; the input rows are not modified.
func (m ColumnMask) MaskRows(columns []string, rows [][]any) [][]any {
	return m.MaskSourcedRows(columns, nil, rows)
}

// MaskSourcedRows is MaskRows where sources[i], when known, names the table
// columns a result column reads: its source column, so an alias (select
// api_token as t) is masked too, or every column of a whole row (select c
// from customers c), masked when any of them is. A missing source is unknown.
func (m ColumnMask) MaskSourcedRows(columns []string, sources [][]string, rows [][]any) [][]any {
	if len(rows) == 0 || len(m) == 0 {
		return rows
	}
	var masked []int
	for i, c := range columns {
		if m.Masks(c) || i < len(sources) && m.MasksAny(sources[i]) {
			masked = append(masked, i)
		}
	}
	if len(masked) == 0 {
		return rows
	}
	out := make([][]any, len(rows))
	for i, row := range rows {
		next := append([]any(nil), row...)
		for _, idx := range masked {
			if idx < len(next) && next[idx] != nil {
				next[idx] = RedactedValue
			}
		}
		out[i] = next
	}
	return out
}

// MaskRecords masks, in place, every non-null value of a masked column in rows
// keyed by column name. RowKey is never masked.
func (m ColumnMask) MaskRecords(rows []TableRow) {
	if len(m) == 0 {
		return
	}
	for _, r := range rows {
		for key, value := range r {
			if key != RowKey && value != nil && m.Masks(key) {
				r[key] = RedactedValue
			}
		}
	}
}
