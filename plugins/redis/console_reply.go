package redis

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	redisclient "github.com/redis/go-redis/v9"
)

const (
	// Secondary text uses the palette's bright black rather than faint, which
	// halves the foreground and falls below AA contrast on a light theme.
	ansiDim    = "\x1b[90m"
	ansiYellow = "\x1b[33m"
	ansiBold   = "\x1b[1m"
	ansiRed    = "\x1b[31m"
	ansiReset  = "\x1b[0m"
)

func dim(s string) string { return ansiDim + s + ansiReset }

// statusReplies are the simple-string replies redis-cli prints unquoted;
// go-redis returns them as plain strings, like bulk strings.
var statusReplies = map[string]bool{"OK": true, "PONG": true, "QUEUED": true}

// isStatusReply guesses whether a top-level string reply was a simple string.
func isStatusReply(command string, value any, readOnly bool) bool {
	s, ok := value.(string)
	if !ok {
		return false
	}
	return command == "TYPE" || (statusReplies[s] && (!readOnly || command == "PING"))
}

// formatReply renders a reply the way redis-cli does: quoted strings,
// (integer), (nil), numbered and indented arrays, RESP3 maps as key => value.
// status prints a top-level string unquoted, as a status reply.
func formatReply(value any, status bool) string {
	var b strings.Builder
	writeReply(&b, value, "", status)
	return b.String()
}

func writeReply(b *strings.Builder, value any, indent string, status bool) {
	switch v := value.(type) {
	case nil:
		b.WriteString(dim("(nil)"))
	case string:
		if status {
			b.WriteString(escapeReply(v, false))
			return
		}
		b.WriteString(quoteReply(v))
	case []byte:
		b.WriteString(quoteReply(string(v)))
	case int64:
		b.WriteString(dim("(integer) ") + strconv.FormatInt(v, 10))
	case int:
		b.WriteString(dim("(integer) ") + strconv.Itoa(v))
	case float64:
		b.WriteString(dim("(double) ") + strconv.FormatFloat(v, 'g', -1, 64))
	case bool:
		b.WriteString(dim(fmt.Sprintf("(%t)", v)))
	case *big.Int:
		b.WriteString(dim("(big number) ") + v.String())
	case error:
		b.WriteString(ansiRed + "(error) " + escapeReply(v.Error(), false) + ansiReset)
	case []any:
		writeArray(b, v, indent)
	case []string:
		items := make([]any, len(v))
		for i, s := range v {
			items[i] = s
		}
		writeArray(b, items, indent)
	case map[any]any:
		writeMap(b, v, indent)
	case map[string]any:
		m := make(map[any]any, len(v))
		for k, item := range v {
			m[k] = item
		}
		writeMap(b, m, indent)
	default:
		fmt.Fprint(b, v)
	}
}

func writeArray(b *strings.Builder, items []any, indent string) {
	if len(items) == 0 {
		b.WriteString(dim("(empty array)"))
		return
	}
	width := len(strconv.Itoa(len(items)))
	for i, item := range items {
		if i > 0 {
			b.WriteString("\n" + indent)
		}
		label := fmt.Sprintf("%*d) ", width, i+1)
		b.WriteString(dim(label))
		writeReply(b, item, indent+strings.Repeat(" ", len(label)), false)
	}
}

func writeMap(b *strings.Builder, m map[any]any, indent string) {
	if len(m) == 0 {
		b.WriteString(dim("(empty hash)"))
		return
	}
	keys := make([]any, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
	width := len(strconv.Itoa(len(keys)))
	for i, k := range keys {
		if i > 0 {
			b.WriteString("\n" + indent)
		}
		label := fmt.Sprintf("%*d# ", width, i+1)
		b.WriteString(dim(label))
		writeReply(b, k, indent, false)
		b.WriteString(" => ")
		writeReply(b, m[k], indent+strings.Repeat(" ", len(label)), false)
	}
}

// quoteReply quotes a string like redis-cli, escaping control bytes and
// invalid UTF-8 but keeping printable Unicode readable.
func quoteReply(s string) string {
	return `"` + escapeReply(s, true) + `"`
}

// escapeReply writes control and invalid bytes as escapes, so no reply text
// (a script's error or status reply included) can drive the terminal; quote
// also escapes the quote and backslash of a quoted string.
func escapeReply(s string, quote bool) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case quote && (r == '"' || r == '\\'):
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case !unicode.IsPrint(r):
			if r < 0x100 {
				fmt.Fprintf(&b, `\x%02x`, r)
			} else {
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		default:
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

// renderReplyError renders a failed command; a missing value is a reply, not an
// error.
func renderReplyError(err error) (string, bool) {
	if errors.Is(err, redisclient.Nil) {
		return dim("(nil)"), true
	}
	var redisError redisclient.Error
	if errors.As(err, &redisError) {
		return ansiRed + "(error) " + escapeReply(redisError.Error(), false) + ansiReset, true
	}
	return "", false
}
