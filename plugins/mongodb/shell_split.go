package mongodb

import (
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
)

// splitShell splits console input into statements: at a top-level ";", or at
// a top-level line break unless the next line continues a chain with ".".
// Brackets, strings, comments and regular expressions never split.
func splitShell(src string) []sqldb.StatementSpan {
	var out []sqldb.StatementSpan
	start := 0
	depth := 0
	significant := false
	var prev byte
	flush := func(end int) {
		if significant {
			raw := src[start:end]
			text := strings.TrimSpace(raw)
			lead := start + strings.Index(raw, text)
			out = append(out, sqldb.StatementSpan{Text: text, Start: lead, End: lead + len(text)})
		}
		significant = false
		prev = 0
	}
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			i--
			continue
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				i = len(src)
			} else {
				i += end + 3
			}
			continue
		case c == '"' || c == '\'' || (c == '/' && regexAllowed(prev)):
			i = skipQuoted(src, i, c)
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ')' || c == ']' || c == '}':
			if depth > 0 {
				depth--
			}
		case c == ';' && depth == 0:
			flush(i)
			start = i + 1
			continue
		case c == '\n' && depth == 0 && significant && !continuesChain(src[i+1:]):
			flush(i)
			start = i + 1
			continue
		}
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			significant = true
			prev = c
		}
	}
	flush(len(src))
	return out
}

// regexAllowed reports a "/" that starts a regular expression rather than a
// division, judged by the previous significant character.
func regexAllowed(prev byte) bool {
	return prev == 0 || strings.IndexByte("(,:[{=!&|?;", prev) >= 0
}

func skipQuoted(src string, i int, quote byte) int {
	for j := i + 1; j < len(src); j++ {
		switch src[j] {
		case '\\':
			j++
		case quote:
			return j
		case '\n':
			return j - 1
		}
	}
	return len(src) - 1
}

// continuesChain reports that the text after a line break starts with ".",
// past blank space and comments.
func continuesChain(rest string) bool {
	for {
		rest = strings.TrimLeft(rest, " \t\r\n")
		switch {
		case strings.HasPrefix(rest, "//"):
			i := strings.IndexByte(rest, '\n')
			if i < 0 {
				return false
			}
			rest = rest[i+1:]
		case strings.HasPrefix(rest, "/*"):
			i := strings.Index(rest, "*/")
			if i < 0 {
				return false
			}
			rest = rest[i+2:]
		default:
			return strings.HasPrefix(rest, ".")
		}
	}
}

// utf16Len counts the UTF-16 code units of s, the unit editors count in.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// byteOffset converts a UTF-16 offset in s to a byte offset, clamped to s.
func byteOffset(s string, units int) int {
	n := 0
	for i, r := range s {
		if n >= units {
			return i
		}
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return len(s)
}

func unitRange(src string, from, to int) *sqldb.TextRange {
	from = min(max(from, 0), len(src))
	to = min(max(to, from), len(src))
	return &sqldb.TextRange{From: utf16Len(src[:from]), To: utf16Len(src[:to])}
}
