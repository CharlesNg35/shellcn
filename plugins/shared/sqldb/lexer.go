package sqldb

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Syntax selects the lexical rules of a SQL dialect: how strings, identifiers
// and comments are quoted, which decide where a statement really ends.
type Syntax int

const (
	PostgresSyntax Syntax = iota
	MySQLSyntax
)

// BeginStatement opens a transaction in the dialect.
func (s Syntax) BeginStatement() string {
	if s == MySQLSyntax {
		return "START TRANSACTION"
	}
	return "BEGIN"
}

func (s Syntax) String() string {
	if s == MySQLSyntax {
		return "mysql"
	}
	return "postgres"
}

type tokenKind int

const (
	tokSpace tokenKind = iota
	tokComment
	tokWord
	tokQuotedIdent
	tokString
	tokNumber
	tokPunct
	tokParam
)

type token struct {
	kind  tokenKind
	text  string
	start int
	end   int
}

func (t token) significant() bool { return t.kind != tokSpace && t.kind != tokComment }

func (t token) upper() string { return strings.ToUpper(t.text) }

type lexer struct {
	syntax Syntax
	src    string
	pos    int
	// MySQL executes the body of /*! ... */ comments, so they are lexed as code.
	inExecComment bool
	// noBackslashEscapes lexes MySQL strings as under sql_mode
	// NO_BACKSLASH_ESCAPES, where a backslash is an ordinary character.
	noBackslashEscapes bool
}

func tokenize(syntax Syntax, src string) []token {
	return tokenizeMode(syntax, src, false)
}

func tokenizeMode(syntax Syntax, src string, noBackslashEscapes bool) []token {
	lx := &lexer{syntax: syntax, src: src, noBackslashEscapes: noBackslashEscapes}
	var out []token
	for lx.pos < len(src) {
		start := lx.pos
		kind := lx.next()
		out = append(out, token{kind: kind, text: src[start:lx.pos], start: start, end: lx.pos})
	}
	return out
}

func (lx *lexer) peek(offset int) byte {
	if i := lx.pos + offset; i < len(lx.src) {
		return lx.src[i]
	}
	return 0
}

func (lx *lexer) next() tokenKind {
	c := lx.src[lx.pos]
	switch {
	case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
		for lx.pos < len(lx.src) && strings.IndexByte(" \t\n\r\f", lx.src[lx.pos]) >= 0 {
			lx.pos++
		}
		return tokSpace
	case c == '-' && lx.peek(1) == '-' && lx.lineCommentAllowed():
		lx.skipLine()
		return tokComment
	case c == '#' && lx.syntax == MySQLSyntax:
		lx.skipLine()
		return tokComment
	case c == '/' && lx.peek(1) == '*':
		if lx.syntax == MySQLSyntax && lx.peek(2) == '!' {
			lx.pos += 3
			for lx.pos < len(lx.src) && isDigit(lx.src[lx.pos]) {
				lx.pos++
			}
			lx.inExecComment = true
			return tokSpace
		}
		lx.skipBlockComment()
		return tokComment
	case c == '*' && lx.peek(1) == '/' && lx.inExecComment:
		lx.pos += 2
		lx.inExecComment = false
		return tokSpace
	case c == '\'':
		lx.skipQuoted('\'', lx.mysqlEscapes())
		return tokString
	case c == '"':
		lx.skipQuoted('"', lx.mysqlEscapes())
		if lx.syntax == MySQLSyntax {
			return tokString
		}
		return tokQuotedIdent
	case c == '`' && lx.syntax == MySQLSyntax:
		lx.skipQuoted('`', false)
		return tokQuotedIdent
	case (c == 'E' || c == 'e') && lx.peek(1) == '\'' && lx.syntax == PostgresSyntax:
		lx.pos++
		lx.skipQuoted('\'', true)
		return tokString
	case c == '$' && lx.syntax == PostgresSyntax:
		if tag, ok := lx.dollarTag(); ok {
			lx.skipDollarQuoted(tag)
			return tokString
		}
		lx.pos++
		for lx.pos < len(lx.src) && isDigit(lx.src[lx.pos]) {
			lx.pos++
		}
		return tokParam
	case isDigit(c):
		for lx.pos < len(lx.src) && (isDigit(lx.src[lx.pos]) || lx.src[lx.pos] == '.') {
			lx.pos++
		}
		return tokNumber
	}
	r, size := utf8.DecodeRuneInString(lx.src[lx.pos:])
	if isWordStart(r) {
		lx.pos += size
		for lx.pos < len(lx.src) {
			r, size := utf8.DecodeRuneInString(lx.src[lx.pos:])
			if !isWordPart(r) {
				break
			}
			lx.pos += size
		}
		return tokWord
	}
	lx.pos += size
	return tokPunct
}

func (lx *lexer) mysqlEscapes() bool {
	return lx.syntax == MySQLSyntax && !lx.noBackslashEscapes
}

// lineCommentAllowed applies MySQL's rule that "--" opens a comment only when
// followed by whitespace, so "1--1" stays arithmetic there.
func (lx *lexer) lineCommentAllowed() bool {
	if lx.syntax != MySQLSyntax {
		return true
	}
	next := lx.peek(2)
	return next == 0 || next == ' ' || next == '\t' || next == '\n' || next == '\r'
}

func (lx *lexer) skipLine() {
	if i := strings.IndexByte(lx.src[lx.pos:], '\n'); i >= 0 {
		lx.pos += i + 1
		return
	}
	lx.pos = len(lx.src)
}

// skipBlockComment honours PostgreSQL's nested block comments; MySQL does not
// nest, which the depth counter reproduces when the syntax says so.
func (lx *lexer) skipBlockComment() {
	lx.pos += 2
	depth := 1
	for lx.pos < len(lx.src) {
		switch {
		case lx.src[lx.pos] == '*' && lx.peek(1) == '/':
			lx.pos += 2
			depth--
			if depth == 0 {
				return
			}
		case lx.src[lx.pos] == '/' && lx.peek(1) == '*' && lx.syntax == PostgresSyntax:
			lx.pos += 2
			depth++
		default:
			lx.pos++
		}
	}
}

func (lx *lexer) skipQuoted(quote byte, backslashEscapes bool) {
	lx.pos++
	for lx.pos < len(lx.src) {
		c := lx.src[lx.pos]
		switch {
		case backslashEscapes && c == '\\':
			lx.pos += 2
		case c == quote && lx.peek(1) == quote:
			lx.pos += 2
		case c == quote:
			lx.pos++
			return
		default:
			lx.pos++
		}
	}
	lx.pos = len(lx.src)
}

func (lx *lexer) dollarTag() (string, bool) {
	if lx.pos > 0 {
		if r, _ := utf8.DecodeLastRuneInString(lx.src[:lx.pos]); isWordPart(r) {
			return "", false
		}
	}
	end := lx.pos + 1
	for end < len(lx.src) && lx.src[end] != '$' {
		r, size := utf8.DecodeRuneInString(lx.src[end:])
		if (end == lx.pos+1 && !isWordStart(r)) || !isWordPart(r) {
			return "", false
		}
		end += size
	}
	if end >= len(lx.src) {
		return "", false
	}
	return lx.src[lx.pos : end+1], true
}

func (lx *lexer) skipDollarQuoted(tag string) {
	lx.pos += len(tag)
	if i := strings.Index(lx.src[lx.pos:], tag); i >= 0 {
		lx.pos += i + len(tag)
		return
	}
	lx.pos = len(lx.src)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isWordStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }

func isWordPart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
