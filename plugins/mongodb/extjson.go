package mongodb

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// editableExtJSON renders a document as indented Extended JSON that parses
// back to the identical BSON document. Field order is kept; int64, decimal and
// non-finite doubles keep their type wrappers; int32 stays a plain integer and
// a double always carries a decimal point, so re-parsing never changes a type.
func editableExtJSON(doc bson.D) (string, error) {
	var compact bytes.Buffer
	if err := writeExtJSON(&compact, doc); err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact.Bytes(), "", "  "); err != nil {
		return "", err
	}
	return out.String(), nil
}

func writeExtJSON(b *bytes.Buffer, value any) error {
	switch v := value.(type) {
	case bson.D:
		b.WriteByte('{')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(b, e.Key)
			b.WriteByte(':')
			if err := writeExtJSON(b, e.Value); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case bson.A:
		b.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeExtJSON(b, item); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case string:
		writeJSONString(b, v)
	case int32:
		b.WriteString(strconv.FormatInt(int64(v), 10))
	case int64:
		fmt.Fprintf(b, `{"$numberLong":"%d"}`, v)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return writeCanonical(b, v)
		}
		text := strconv.FormatFloat(v, 'g', -1, 64)
		if !strings.ContainsAny(text, ".eE") {
			text += ".0"
		}
		b.WriteString(text)
	case bson.DateTime:
		t := v.Time().UTC()
		if t.Year() < 1970 || t.Year() > 9999 {
			return writeCanonical(b, v)
		}
		fmt.Fprintf(b, `{"$date":%q}`, t.Format("2006-01-02T15:04:05.999Z07:00"))
	default:
		return writeCanonical(b, v)
	}
	return nil
}

func writeJSONString(b *bytes.Buffer, s string) {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b.Truncate(b.Len() - 1)
}

func writeCanonical(b *bytes.Buffer, value any) error {
	raw, err := bson.MarshalExtJSON(bson.D{{Key: "v", Value: value}}, true, false)
	if err != nil {
		return err
	}
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return err
	}
	b.Write(wrapper["v"])
	return nil
}

// parseDocument reads Extended JSON (canonical or relaxed) keeping the
// author's field order.
func parseDocument(raw string) (bson.D, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: document is empty", plugin.ErrInvalidInput)
	}
	if err := checkNesting(raw); err != nil {
		return nil, err
	}
	var doc bson.D
	if err := bson.UnmarshalExtJSON([]byte(raw), false, &doc); err != nil {
		return nil, fmt.Errorf("%w: invalid MongoDB Extended JSON: %w", plugin.ErrInvalidInput, err)
	}
	return doc, nil
}

// checkNesting refuses JSON nested deeper than BSON allows. The Extended JSON
// decoder recurses per level, and a deep enough input overflows the stack,
// which no recover can catch.
func checkNesting(raw string) error {
	depth, inString, escaped := 0, false, false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case inString:
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
		case c == '"':
			inString = true
		case c == '{' || c == '[':
			depth++
			if depth > maxNesting {
				return fmt.Errorf("%w: documents and arrays nest deeper than %d levels", plugin.ErrInvalidInput, maxNesting)
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	return nil
}

// displayDocument converts a document to plain JSON values for read-only views.
// Integers JavaScript cannot hold exactly become strings.
func displayDocument(doc any) (map[string]any, error) {
	raw, err := bson.MarshalExtJSON(doc, false, false)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return exactNumbers(out).(map[string]any), nil
}

func exactNumbers(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for k, item := range v {
			v[k] = exactNumbers(item)
		}
		return v
	case []any:
		for i, item := range v {
			v[i] = exactNumbers(item)
		}
		return v
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return sqldb.DisplayValue("", i)
		}
		if f, err := v.Float64(); err == nil {
			return f
		}
		return v.String()
	default:
		return v
	}
}
