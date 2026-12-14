package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A row's envelope keys (ref, key, links) start with NUL; they address the
// row for the UI and are never data.
func isEnvelopeKey(k string) bool { return strings.HasPrefix(k, "\x00") }

func columnsOf(rows []map[string]any) []string {
	seen := map[string]bool{}
	var cols []string
	for _, row := range rows {
		for k := range row {
			if !seen[k] && !isEnvelopeKey(k) {
				seen[k] = true
				cols = append(cols, k)
			}
		}
	}
	slices.Sort(cols)
	return cols
}

type rowWriter interface {
	begin() error
	row(map[string]any) error
	end(Result) error
}

func newWriter(spec Spec, w io.Writer) rowWriter {
	switch spec.Format {
	case CSV:
		return &csvWriter{w: w, cols: spec.Columns, docs: docColumns(spec)}
	case NDJSON:
		return &jsonWriter{w: w, cols: spec.Columns, docs: docColumns(spec)}
	default:
		return &jsonWriter{w: w, cols: spec.Columns, docs: docColumns(spec), array: true}
	}
}

func docColumns(spec Spec) map[string]bool {
	out := make(map[string]bool, len(spec.JSONColumns))
	for _, c := range spec.JSONColumns {
		out[c] = true
	}
	return out
}

type csvWriter struct {
	w    io.Writer
	cols []string
	docs map[string]bool
	line []byte
}

func (c *csvWriter) begin() error {
	c.line = append(c.line[:0], "\uFEFF"...)
	for i, col := range c.cols {
		if i > 0 {
			c.line = append(c.line, ',')
		}
		c.line = appendCSVField(c.line, col, false)
	}
	return c.flushLine()
}

func (c *csvWriter) row(row map[string]any) error {
	c.line = c.line[:0]
	for i, col := range c.cols {
		if i > 0 {
			c.line = append(c.line, ',')
		}
		text, number := cellText(row[col], c.docs[col])
		c.line = appendCSVField(c.line, text, number)
	}
	return c.flushLine()
}

func (c *csvWriter) flushLine() error {
	c.line = append(c.line, '\r', '\n')
	_, err := c.w.Write(c.line)
	return err
}

func (c *csvWriter) end(Result) error { return nil }

var numericText = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

// Spreadsheets run a cell that starts like a formula, so text that could be
// one is prefixed with a quote to stay text; a plain number cannot be a
// formula and stays a number. Some spreadsheets skip leading whitespace
// (NBSP included) and read full-width signs, so those count as a start too.
// The web exporter applies the same rule (web/src/panels/shared/exportData.ts).
func appendCSVField(dst []byte, s string, number bool) []byte {
	if !number && looksLikeFormula(s) {
		s = "'" + s
	}
	if !strings.ContainsAny(s, "\",\n\r\t") && !strings.HasPrefix(s, "'") {
		return append(dst, s...)
	}
	dst = append(dst, '"')
	dst = append(dst, strings.ReplaceAll(s, `"`, `""`)...)
	return append(dst, '"')
}

// ignoredLead is what a spreadsheet may skip before reading a formula sign:
// whitespace and the byte-order mark (the same set as JavaScript's \s).
func ignoredLead(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' }

func looksLikeFormula(s string) bool {
	if s == strings.TrimSpace(s) && numericText.MatchString(s) {
		return false
	}
	if strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\r") {
		return true
	}
	t := strings.TrimLeftFunc(s, ignoredLead)
	return t != "" && strings.ContainsRune("=+-@\uFF1D\uFF0B\uFF0D\uFF20", []rune(t)[0])
}

// cellText renders one value for a CSV cell and reports whether it is a
// number; exact numbers (json.Number) keep every digit. In a document column
// a JSON document cell is its exact text.
func cellText(v any, doc bool) (string, bool) {
	if text, ok := plugin.AsJSONText(v); ok && doc {
		return text, false
	}
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		return x, false
	case json.Number:
		return x.String(), true
	case bool:
		return strconv.FormatBool(x), false
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case uint64:
		return strconv.FormatUint(x, 10), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano), false
	default:
		b, err := marshal(x)
		if err != nil {
			return "", false
		}
		return string(b), false
	}
}

// jsonValue writes a JSON document cell inline as the document itself, on one
// line with its numbers and keys untouched; text that is not valid JSON is
// written as a string.
func jsonValue(v any, doc bool) ([]byte, error) {
	if text, ok := plugin.AsJSONText(v); ok && doc {
		if doc, valid := plugin.CompactJSONText(text); valid {
			return doc, nil
		}
		return marshal(text)
	}
	return marshal(v)
}

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

type jsonWriter struct {
	w     io.Writer
	cols  []string
	docs  map[string]bool
	array bool
	n     int
	buf   []byte
}

func (j *jsonWriter) begin() error {
	if !j.array {
		return nil
	}
	_, err := io.WriteString(j.w, "[\n")
	return err
}

// row writes the row's columns in their order; JSON objects keep the order
// they are written in, which a map would lose.
func (j *jsonWriter) row(row map[string]any) error {
	j.buf = j.buf[:0]
	if j.array && j.n > 0 {
		j.buf = append(j.buf, ",\n"...)
	}
	j.buf = append(j.buf, '{')
	for i, col := range j.cols {
		if i > 0 {
			j.buf = append(j.buf, ',')
		}
		k, err := marshal(col)
		if err != nil {
			return err
		}
		v, err := jsonValue(row[col], j.docs[col])
		if err != nil {
			v = []byte("null")
		}
		j.buf = append(append(append(j.buf, k...), ':'), v...)
	}
	j.buf = append(j.buf, '}')
	if !j.array {
		j.buf = append(j.buf, '\n')
	}
	j.n++
	_, err := j.w.Write(j.buf)
	return err
}

func (j *jsonWriter) end(res Result) error {
	if !j.array {
		if !res.Truncated {
			return nil
		}
		_, err := fmt.Fprintf(j.w, "{\"$export\":{\"truncated\":true,\"rows\":%d}}\n", res.Rows)
		return err
	}
	tail := "\n]\n"
	if j.n == 0 {
		tail = "]\n"
	}
	_, err := io.WriteString(j.w, tail)
	return err
}
