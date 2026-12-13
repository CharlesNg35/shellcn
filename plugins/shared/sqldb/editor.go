package sqldb

import (
	"strings"
	"unicode/utf8"
)

// TextRange is a range of the editor's text in UTF-16 code units, the unit
// browser editors count positions in. Line marks the whole line holding From
// when only the line of an error is known.
type TextRange struct {
	From int  `json:"from"`
	To   int  `json:"to"`
	Line bool `json:"line,omitempty"`
}

// ErrorLocation is where a driver error points inside the statement that
// failed: a byte offset, or only a zero-based line.
type ErrorLocation struct {
	Offset int
	Line   int
	// LineOnly is set when the driver reports a line but no position in it.
	LineOnly bool
}

// utf16Len counts the UTF-16 code units of s.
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
	if units <= 0 {
		return 0
	}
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

func unitRange(script string, from, to int) TextRange {
	return TextRange{From: utf16Len(script[:from]), To: utf16Len(script[:to])}
}

// StatementAt picks the statement a cursor (byte offset) belongs to: the last
// one starting at or before it, so a cursor later on the line of a terminator
// still runs the statement it ends. A cursor on a later line, between two
// statements, runs the next one.
func StatementAt(script string, spans []StatementSpan, cursor int) int {
	if len(spans) == 0 {
		return -1
	}
	pick := 0
	for i, sp := range spans {
		if sp.Start <= cursor {
			pick = i
		}
	}
	sp := spans[pick]
	if cursor > sp.End && pick+1 < len(spans) && strings.Contains(script[sp.End:min(cursor, len(script))], "\n") {
		pick++
	}
	if pick > 0 && trailingComment(script, spans[pick-1], spans[pick], cursor) {
		pick--
	}
	return pick
}

// trailingComment reports a cursor inside a comment that follows the previous
// statement on its own line (`SELECT 1; -- note|`). The splitter hands that
// comment to the next statement, but the reader means the one it annotates.
func trailingComment(script string, prev, next StatementSpan, cursor int) bool {
	if cursor < next.Start || cursor > len(script) || strings.Contains(script[prev.End:cursor], "\n") {
		return false
	}
	return onlyComments(script[next.Start:cursor])
}

// onlyComments reports text made of comments and spaces alone, allowing the
// last comment to be unfinished (the cursor sits inside it).
func onlyComments(s string) bool {
	for i := 0; i < len(s); {
		switch {
		case s[i] == ' ' || s[i] == '\t' || s[i] == '\r':
			i++
		case strings.HasPrefix(s[i:], "--"), strings.HasPrefix(s[i:], "//"):
			return true
		case strings.HasPrefix(s[i:], "/*"):
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return true
			}
			i += end + 4
		default:
			return false
		}
	}
	return true
}

// errorRange maps an error location inside one statement to the editor range
// to highlight: the token at the offset, or the whole line.
func errorRange(syntax Syntax, script string, span StatementSpan, loc ErrorLocation) TextRange {
	stmt := span.Text
	if loc.LineOnly {
		offset := lineStart(stmt, loc.Line)
		r := unitRange(script, span.Start+offset, span.Start+offset)
		r.Line = true
		return r
	}
	offset := min(max(loc.Offset, 0), len(stmt))
	end := offset
	for _, t := range tokenize(syntax, stmt) {
		if t.start <= offset && offset < t.end && t.kind != tokSpace {
			offset, end = t.start, t.end
			break
		}
	}
	if end == offset && offset < len(stmt) {
		_, size := utf8.DecodeRuneInString(stmt[offset:])
		end = offset + size
	}
	return unitRange(script, span.Start+offset, span.Start+end)
}

func lineStart(s string, line int) int {
	offset := 0
	for i := 0; i < line; i++ {
		next := strings.IndexByte(s[offset:], '\n')
		if next < 0 {
			return offset
		}
		offset += next + 1
	}
	return offset
}

// RuneOffset converts a one-based character position, the unit PostgreSQL
// reports error positions in, to a byte offset in s.
func RuneOffset(s string, position int) int {
	if position <= 1 {
		return 0
	}
	n := 1
	for i := range s {
		if n == position {
			return i
		}
		n++
	}
	return len(s)
}
