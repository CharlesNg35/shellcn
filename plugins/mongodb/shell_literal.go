package mongodb

import (
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// shellError is a mongosh input the console cannot translate, with the byte
// range of the statement it points at.
type shellError struct {
	offset int
	length int
	msg    string
}

func (e *shellError) Error() string { return e.msg }

func (e *shellError) Unwrap() error { return plugin.ErrInvalidInput }

// shellInt is an integer literal as written. Like mongosh, the command sends
// it as a double unless NumberInt or NumberLong asks for an integer type; the
// parser keeps it exact until then so those constructors and cursor methods
// such as limit() can read it.
type shellInt int64

// plainNumbers turns the integer literals left in a command into doubles.
// Input nesting is capped by the parser, so the recursion is bounded.
func plainNumbers(value any) any {
	switch v := value.(type) {
	case shellInt:
		return float64(v)
	case bson.D:
		for i := range v {
			v[i].Value = plainNumbers(v[i].Value)
		}
		return v
	case bson.A:
		for i := range v {
			v[i] = plainNumbers(v[i])
		}
		return v
	}
	return value
}

// shellParser reads the subset of mongosh the console accepts: a db call
// chain whose arguments are literals. Nothing is evaluated, so the input can
// never run code; it only becomes a command document.
type shellParser struct {
	src   string
	pos   int
	depth int
}

// maxNesting is BSON's own document depth limit; deeper input is refused
// before the recursive descent can exhaust the stack.
const maxNesting = 100

func (p *shellParser) fail(at, length int, format string, args ...any) error {
	if length <= 0 {
		length = 1
	}
	return &shellError{offset: at, length: length, msg: fmt.Sprintf(format, args...) + fmt.Sprintf(" (at %s)", p.where(at))}
}

func (p *shellParser) where(at int) string {
	line := strings.Count(p.src[:min(at, len(p.src))], "\n") + 1
	col := at - strings.LastIndexByte(p.src[:min(at, len(p.src))], '\n')
	return fmt.Sprintf("line %d, column %d", line, col)
}

func (p *shellParser) eof() bool {
	p.skipSpace()
	return p.pos >= len(p.src)
}

func (p *shellParser) skipSpace() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			p.pos++
		case strings.HasPrefix(p.src[p.pos:], "//"):
			if i := strings.IndexByte(p.src[p.pos:], '\n'); i >= 0 {
				p.pos += i + 1
			} else {
				p.pos = len(p.src)
			}
		case strings.HasPrefix(p.src[p.pos:], "/*"):
			if i := strings.Index(p.src[p.pos+2:], "*/"); i >= 0 {
				p.pos += i + 4
			} else {
				p.pos = len(p.src)
			}
		default:
			return
		}
	}
}

func (p *shellParser) peek() byte {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return 0
	}
	return p.src[p.pos]
}

func (p *shellParser) accept(c byte) bool {
	if p.peek() == c {
		p.pos++
		return true
	}
	return false
}

func (p *shellParser) expect(c byte, what string) error {
	if p.accept(c) {
		return nil
	}
	return p.fail(p.pos, 1, "expected %s", what)
}

func isIdentStart(r rune) bool { return r == '_' || r == '$' || unicode.IsLetter(r) }

func isIdentPart(r rune) bool { return isIdentStart(r) || unicode.IsDigit(r) }

// ident reads a name; it returns "" without moving when none starts here.
func (p *shellParser) ident() string {
	p.skipSpace()
	start := p.pos
	for p.pos < len(p.src) {
		r, size := utf8.DecodeRuneInString(p.src[p.pos:])
		if (p.pos == start && !isIdentStart(r)) || !isIdentPart(r) {
			break
		}
		p.pos += size
	}
	return p.src[start:p.pos]
}

func (p *shellParser) value() (any, error) {
	if p.depth >= maxNesting {
		return nil, p.fail(p.pos, 1, "values nest deeper than %d levels", maxNesting)
	}
	p.depth++
	defer func() { p.depth-- }()
	switch c := p.peek(); {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"' || c == '\'':
		return p.str()
	case c == '/':
		return p.regex()
	case c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9'):
		return p.number()
	case c == 0:
		return nil, p.fail(p.pos, 1, "expected a value")
	}
	start := p.pos
	name := p.ident()
	switch name {
	case "":
		return nil, p.fail(start, 1, "unexpected %q: only literal values are allowed", p.src[start:start+1])
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	case "Infinity":
		return math.Inf(1), nil
	case "NaN":
		return math.NaN(), nil
	case "new":
		next := p.pos
		ctor := p.ident()
		if ctor == "" || p.peek() != '(' {
			return nil, p.fail(next, len(ctor), "expected a constructor after new")
		}
		return p.constructor(ctor, next)
	}
	if p.peek() == '(' {
		return p.constructor(name, start)
	}
	return nil, p.fail(start, len(name), "%s is not a literal: variables and expressions are not supported", name)
}

func (p *shellParser) object() (bson.D, error) {
	p.pos++
	doc := bson.D{}
	for {
		if p.accept('}') {
			return doc, nil
		}
		var key string
		switch c := p.peek(); {
		case c == '"' || c == '\'':
			s, err := p.str()
			if err != nil {
				return nil, err
			}
			key = s
		case c >= '0' && c <= '9':
			start := p.pos
			for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
				p.pos++
			}
			key = p.src[start:p.pos]
		default:
			key = p.ident()
			if key == "" {
				return nil, p.fail(p.pos, 1, "expected a field name or }")
			}
		}
		if err := p.expect(':', "':' after field "+strconv.Quote(key)); err != nil {
			return nil, err
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		doc = append(doc, bson.E{Key: key, Value: v})
		if p.accept(',') {
			continue
		}
		if err := p.expect('}', "',' or '}'"); err != nil {
			return nil, err
		}
		return doc, nil
	}
}

func (p *shellParser) array() (bson.A, error) {
	p.pos++
	arr := bson.A{}
	for {
		if p.accept(']') {
			return arr, nil
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
		if p.accept(',') {
			continue
		}
		if err := p.expect(']', "',' or ']'"); err != nil {
			return nil, err
		}
		return arr, nil
	}
}

func (p *shellParser) str() (string, error) {
	p.skipSpace()
	start := p.pos
	quote := p.src[p.pos]
	p.pos++
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == quote:
			p.pos++
			return b.String(), nil
		case c == '\n':
			return "", p.fail(start, p.pos-start, "unterminated string")
		case c == '\\' && p.pos+1 < len(p.src):
			p.pos++
			e := p.src[p.pos]
			p.pos++
			switch e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case '0':
				b.WriteByte(0)
			case 'u':
				if p.pos+4 > len(p.src) {
					return "", p.fail(p.pos-2, 2, "invalid \\u escape")
				}
				n, err := strconv.ParseUint(p.src[p.pos:p.pos+4], 16, 32)
				if err != nil {
					return "", p.fail(p.pos-2, 6, "invalid \\u escape")
				}
				b.WriteRune(rune(n))
				p.pos += 4
			default:
				b.WriteByte(e)
			}
		default:
			b.WriteByte(c)
			p.pos++
		}
	}
	return "", p.fail(start, p.pos-start, "unterminated string")
}

func (p *shellParser) number() (any, error) {
	p.skipSpace()
	start := p.pos
	if c := p.src[p.pos]; c == '-' || c == '+' {
		p.pos++
	}
	if strings.HasPrefix(p.src[p.pos:], "Infinity") {
		p.pos += len("Infinity")
		return math.Inf(map[bool]int{true: -1, false: 1}[p.src[start] == '-']), nil
	}
	digits := p.pos
	isFloat := false
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c >= '0' && c <= '9':
		case c == '.' || c == 'e' || c == 'E':
			isFloat = true
		case (c == '-' || c == '+') && (p.src[p.pos-1] == 'e' || p.src[p.pos-1] == 'E'):
		default:
			goto done
		}
		p.pos++
	}
done:
	text := p.src[start:p.pos]
	if p.pos == digits {
		return nil, p.fail(start, max(1, p.pos-start), "expected a number")
	}
	if !isFloat {
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return shellInt(n), nil
		}
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, p.fail(start, len(text), "invalid number %s", text)
	}
	return f, nil
}

func (p *shellParser) regex() (any, error) {
	start := p.pos
	p.pos++
	inClass := false
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == '\\':
			p.pos += 2
			continue
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '\n':
			return nil, p.fail(start, p.pos-start, "unterminated regular expression")
		case c == '/' && !inClass:
			pattern := p.src[start+1 : p.pos]
			p.pos++
			flagsAt := p.pos
			for p.pos < len(p.src) && strings.IndexByte("imsxu", p.src[p.pos]) >= 0 {
				p.pos++
			}
			if p.pos < len(p.src) && isIdentPart(rune(p.src[p.pos])) {
				return nil, p.fail(p.pos, 1, "unsupported regular expression flag %q", p.src[p.pos:p.pos+1])
			}
			return bson.Regex{Pattern: pattern, Options: sortedFlags(p.src[flagsAt:p.pos])}, nil
		}
		p.pos++
	}
	return nil, p.fail(start, p.pos-start, "unterminated regular expression")
}

// sortedFlags orders regex options alphabetically, as BSON requires.
func sortedFlags(flags string) string {
	var b strings.Builder
	for _, f := range "imsux" {
		if strings.ContainsRune(flags, f) {
			b.WriteRune(f)
		}
	}
	return b.String()
}

// args reads a parenthesised argument list.
func (p *shellParser) args() ([]any, []int, error) {
	if err := p.expect('(', "'('"); err != nil {
		return nil, nil, err
	}
	var out []any
	var at []int
	for {
		if p.accept(')') {
			return out, at, nil
		}
		p.skipSpace()
		at = append(at, p.pos)
		v, err := p.value()
		if err != nil {
			return nil, nil, err
		}
		out = append(out, v)
		if p.accept(',') {
			continue
		}
		if err := p.expect(')', "',' or ')'"); err != nil {
			return nil, nil, err
		}
		return out, at, nil
	}
}

func (p *shellParser) constructor(name string, at int) (any, error) {
	args, _, err := p.args()
	if err != nil {
		return nil, err
	}
	span := p.pos - at
	str := func() (string, bool) {
		if len(args) != 1 {
			return "", false
		}
		s, ok := args[0].(string)
		return s, ok
	}
	switch name {
	case "ObjectId", "ObjectID":
		if len(args) == 0 {
			return bson.NewObjectID(), nil
		}
		s, ok := str()
		if !ok {
			return nil, p.fail(at, span, "ObjectId takes a 24-character hex string")
		}
		id, err := bson.ObjectIDFromHex(s)
		if err != nil {
			return nil, p.fail(at, span, "ObjectId %q is not a 24-character hex string", s)
		}
		return id, nil
	case "ISODate", "Date":
		if len(args) == 0 {
			return bson.NewDateTimeFromTime(time.Now()), nil
		}
		switch v := args[0].(type) {
		case string:
			t, ok := parseShellDate(v)
			if !ok {
				return nil, p.fail(at, span, "%s %q is not an ISO-8601 date", name, v)
			}
			return bson.NewDateTimeFromTime(t), nil
		case shellInt:
			return bson.DateTime(int64(v)), nil
		case float64:
			return bson.DateTime(int64(v)), nil
		}
		return nil, p.fail(at, span, "%s takes a date string or milliseconds", name)
	case "NumberLong":
		if len(args) == 1 {
			switch v := args[0].(type) {
			case shellInt:
				return int64(v), nil
			case string:
				if n, err := strconv.ParseInt(v, 10, 64); err == nil {
					return n, nil
				}
			}
		}
		return nil, p.fail(at, span, "NumberLong takes an integer or an integer string")
	case "NumberInt":
		if len(args) == 1 {
			switch v := args[0].(type) {
			case shellInt:
				if v >= math.MinInt32 && v <= math.MaxInt32 {
					return int32(v), nil
				}
			case string:
				if n, err := strconv.ParseInt(v, 10, 32); err == nil {
					return int32(n), nil
				}
			}
		}
		return nil, p.fail(at, span, "NumberInt takes a 32-bit integer")
	case "NumberDecimal", "Decimal128":
		text := ""
		if s, ok := str(); ok {
			text = s
		} else if len(args) == 1 {
			text = fmt.Sprint(args[0])
		}
		d, err := bson.ParseDecimal128(text)
		if err != nil {
			return nil, p.fail(at, span, "%s takes a decimal string", name)
		}
		return d, nil
	case "UUID":
		s, ok := str()
		raw, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
		if !ok || err != nil || len(raw) != 16 {
			return nil, p.fail(at, span, "UUID takes a 32-digit hex string")
		}
		return bson.Binary{Subtype: bson.TypeBinaryUUID, Data: raw}, nil
	case "Timestamp":
		if len(args) == 2 {
			t, ok1 := args[0].(shellInt)
			i, ok2 := args[1].(shellInt)
			if ok1 && ok2 && t >= 0 && i >= 0 && t <= math.MaxUint32 && i <= math.MaxUint32 {
				return bson.Timestamp{T: uint32(t), I: uint32(i)}, nil
			}
		}
		return nil, p.fail(at, span, "Timestamp takes seconds and an increment")
	}
	return nil, p.fail(at, len(name), "%s() is not supported: use a literal or ObjectId, ISODate, NumberLong, NumberInt, NumberDecimal, UUID or Timestamp", name)
}

func parseShellDate(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}
