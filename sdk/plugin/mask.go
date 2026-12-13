package plugin

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
)

var (
	urlPassword = regexp.MustCompile(`(?i)([a-z][a-z0-9+.\-]*://[^\s/?#@:]*):([^\s/?#]+)@`)
	// A key=value secret in a connection string, DSN or query string; quoted
	// values (libpq) may hold spaces.
	keyedSecret = regexp.MustCompile(`(?i)(^|[\s;&?,])((?:password|passwd|pwd|secret|token|access[_-]?token|refresh[_-]?token|api[_-]?key|access[_-]?key|secret[_-]?key|client[_-]?secret|sig|signature)\s*=\s*)('[^']*'|"[^"]*"|[^\s;&,]+)`)
)

// MaskCredentials masks the credentials embedded in a string and keeps the
// rest readable: the password of a URL's userinfo
// ("postgres://app:********@db/prod") and password, token, key and secret
// values in a connection string or query ("Password=********;"). A user name
// stays visible. Masking an already masked string changes nothing.
func MaskCredentials(s string) string {
	if !strings.ContainsAny(s, "@=") {
		return s
	}
	s = urlPassword.ReplaceAllString(s, "${1}:"+RedactedValue+"@")
	return keyedSecret.ReplaceAllString(s, "${1}${2}"+RedactedValue)
}

// ColumnMask lists regular expressions over result column names; a matching
// column's values are masked (api_token, password_hash, session_id). Use it
// for query and grid results whose columns are known only at run time.
type ColumnMask []string

// DefaultColumnMask is the mask a connection uses when its configuration
// names none.
func DefaultColumnMask() ColumnMask {
	return ColumnMask{
		`(?i)password`,
		`(?i)passwd`,
		`(?i)secret`,
		`(?i)token`,
		`(?i)api[_-]?key`,
		`(?i)private[_-]?key`,
		`(?i)credential`,
		`(?i)^session$`,
		`(?i)session[_-]?(id|key|token|data)$`,
		`(?i)sessid`,
		`(?i)cookie`,
	}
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
	if len(rows) == 0 || len(m) == 0 {
		return rows
	}
	var masked []int
	for i, c := range columns {
		if m.Masks(c) {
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
