package sqldb

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// KeywordPattern restricts a bare word spliced into SQL unquoted.
const KeywordPattern = `^[A-Za-z_][A-Za-z0-9_]{0,62}$`

var keywordRE = regexp.MustCompile(KeywordPattern)

// Identifiers is one engine's rule for quoted identifiers. Names that pass may
// hold spaces, quotes and unicode, so they must only reach SQL through the
// dialect's quoter or as a bind parameter.
type Identifiers struct {
	MaxRunes int
	MaxBytes int
}

// PostgresIdentifiers caps names at 63 bytes: PostgreSQL silently truncates
// longer ones, which would let a long name act on a different object.
var PostgresIdentifiers = Identifiers{MaxBytes: 63}

// MySQLIdentifiers caps names at 64 characters.
var MySQLIdentifiers = Identifiers{MaxRunes: 64}

// notSpace spells out the ASCII whitespace class: \s and \S match Unicode
// spaces in browsers but only ASCII ones in Go, so manifest regexes avoid them.
const notSpace = `[^ \t\n\r\f\v]`

// Validator is the form rule for a new name: no surrounding whitespace and at
// most the engine's limit in characters. New re-checks it on the server,
// including the byte limit a regex cannot express.
func (r Identifiers) Validator() plugin.Validator {
	return plugin.Validator{
		Type:    plugin.ValidatorRegex,
		Value:   fmt.Sprintf(`^%s(?:.{0,%d}%s)?$`, notSpace, r.maxChars()-2, notSpace),
		Message: fmt.Sprintf("Names cannot start or end with a space and are limited to %s.", r.limit()),
	}
}

func (r Identifiers) maxChars() int {
	if r.MaxRunes > 0 {
		return r.MaxRunes
	}
	return r.MaxBytes
}

func (r Identifiers) limit() string {
	if r.MaxBytes > 0 {
		return fmt.Sprintf("%d bytes", r.MaxBytes)
	}
	return fmt.Sprintf("%d characters", r.MaxRunes)
}

// Existing validates the name of an object that already exists. It is kept
// verbatim: surrounding whitespace is part of the name.
func (r Identifiers) Existing(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" || !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("%w: invalid identifier %q", plugin.ErrInvalidInput, raw)
	}
	if (r.MaxRunes > 0 && utf8.RuneCountInString(raw) > r.MaxRunes) ||
		(r.MaxBytes > 0 && len(raw) > r.MaxBytes) {
		return "", fmt.Errorf("%w: name %q is too long: names are limited to %s", plugin.ErrInvalidInput, raw, r.limit())
	}
	return raw, nil
}

// New validates a name being created or renamed to. Leading or trailing
// whitespace is rejected rather than trimmed, so the stored name is exactly
// what the user sees.
func (r Identifiers) New(raw string) (string, error) {
	name, err := r.Existing(raw)
	if err != nil {
		return "", err
	}
	first, _ := utf8.DecodeRuneInString(name)
	last, _ := utf8.DecodeLastRuneInString(name)
	if unicode.IsSpace(first) || unicode.IsSpace(last) {
		return "", fmt.Errorf("%w: name %q must not start or end with whitespace", plugin.ErrInvalidInput, raw)
	}
	return name, nil
}

// Optional is Existing for an optional filter; blank means "not set".
func (r Identifiers) Optional(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	return r.Existing(raw)
}

// List splits a free-text list of existing names on commas and whitespace,
// validates each, and quotes it with quote.
func (r Identifiers) List(raw string, quote func(string) string) ([]string, error) {
	parts := strings.FieldsFunc(raw, func(c rune) bool {
		return c == ',' || c == '\n' || c == '\r' || c == '\t' || c == ' '
	})
	return r.quoteEach(parts, quote)
}

// ListValue reads a list of existing names supplied either as a multiselect
// array (items kept verbatim) or as free text (see List).
func (r Identifiers) ListValue(v any, quote func(string) string) ([]string, error) {
	switch t := v.(type) {
	case string:
		return r.List(t, quote)
	case []string:
		return r.quoteEach(t, quote)
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			parts = append(parts, fmt.Sprint(item))
		}
		return r.quoteEach(parts, quote)
	default:
		return nil, fmt.Errorf("%w: columns must be a list of column names", plugin.ErrInvalidInput)
	}
}

func (r Identifiers) quoteEach(parts []string, quote func(string) string) ([]string, error) {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		id, err := r.Existing(part)
		if err != nil {
			return nil, err
		}
		if quote != nil {
			id = quote(id)
		}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: at least one column is required", plugin.ErrInvalidInput)
	}
	return out, nil
}

// SafeKeyword validates a bare word spliced into SQL unquoted (a charset or
// collation name), so it stays restricted to plain identifier characters.
func SafeKeyword(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !keywordRE.MatchString(raw) {
		return "", fmt.Errorf("%w: invalid name %q", plugin.ErrInvalidInput, raw)
	}
	return raw, nil
}

// QuoteIdent quotes a name as a standard SQL (double-quoted) identifier.
func QuoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func Qualified(schema, name string) string {
	return QuoteIdent(schema) + "." + QuoteIdent(name)
}
