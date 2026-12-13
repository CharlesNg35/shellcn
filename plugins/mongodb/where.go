package mongodb

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// whereDocument turns the grid's per-column filters into one query document.
// Comparison values are typed from their text (ObjectId, bool, number, date),
// and equality also matches the literal string so a value stored as text is
// still found.
func whereDocument(filters []plugin.ColumnFilter) (bson.M, error) {
	if len(filters) == 0 {
		return bson.M{}, nil
	}
	clauses := make([]any, 0, len(filters))
	for _, f := range filters {
		if err := checkField(f.Field); err != nil {
			return nil, err
		}
		clauses = append(clauses, bson.M{f.Field: fieldCondition(f)})
	}
	if len(clauses) == 1 {
		return clauses[0].(bson.M), nil
	}
	return bson.M{"$and": clauses}, nil
}

// andFilters combines non-empty query documents.
func andFilters(docs ...bson.M) bson.M {
	parts := make([]any, 0, len(docs))
	for _, d := range docs {
		if len(d) > 0 {
			parts = append(parts, d)
		}
	}
	switch len(parts) {
	case 0:
		return bson.M{}
	case 1:
		return parts[0].(bson.M)
	}
	return bson.M{"$and": parts}
}

// checkField accepts a document field path; a "$" segment would be read by the
// server as an operator ($where, $natural) instead of a field.
func checkField(field string) error {
	for _, part := range strings.Split(field, ".") {
		if part == "" || strings.HasPrefix(part, "$") {
			return fmt.Errorf("%w: invalid field %q", plugin.ErrInvalidInput, field)
		}
	}
	return nil
}

// sortDocument orders by every sort key, then _id so offset pages are stable.
func sortDocument(keys []plugin.SortKey) (bson.D, error) {
	out := bson.D{}
	hasID := false
	for _, k := range keys {
		if err := checkField(k.Field); err != nil {
			return nil, err
		}
		dir := int32(1)
		if k.Desc {
			dir = -1
		}
		hasID = hasID || k.Field == "_id"
		out = append(out, bson.E{Key: k.Field, Value: dir})
	}
	if !hasID {
		out = append(out, bson.E{Key: "_id", Value: int32(1)})
	}
	return out, nil
}

func fieldCondition(f plugin.ColumnFilter) any {
	typed := typedFilterValue(f.Value)
	switch f.Op {
	// "is empty": {$in: [null]} also matches a missing field, and a blank
	// string reads as empty in a document grid too.
	case plugin.FilterNull:
		return bson.M{"$in": bson.A{nil, ""}}
	case plugin.FilterNotNull:
		return bson.M{"$nin": bson.A{nil, ""}}
	case plugin.FilterContains, plugin.FilterStarts, plugin.FilterEnds:
		return bson.M{"$regex": likeRegex(f.Op, f.Value), "$options": "i"}
	case plugin.FilterNotContains:
		return bson.M{"$not": bson.Regex{Pattern: likeRegex(plugin.FilterContains, f.Value), Options: "i"}}
	case plugin.FilterEq:
		return bson.M{"$in": equalCandidates(f.Value, typed)}
	case plugin.FilterNe:
		return bson.M{"$nin": equalCandidates(f.Value, typed)}
	case plugin.FilterGt:
		return bson.M{"$gt": typed}
	case plugin.FilterGte:
		return bson.M{"$gte": typed}
	case plugin.FilterLt:
		return bson.M{"$lt": typed}
	default:
		return bson.M{"$lte": typed}
	}
}

func equalCandidates(raw string, typed any) bson.A {
	if s, ok := typed.(string); ok && s == raw {
		return bson.A{raw}
	}
	return bson.A{typed, raw}
}

func likeRegex(op plugin.FilterOp, term string) string {
	quoted := regexp.QuoteMeta(term)
	switch op {
	case plugin.FilterStarts:
		return "^" + quoted
	case plugin.FilterEnds:
		return quoted + "$"
	default:
		return quoted
	}
}

func typedFilterValue(raw string) any {
	text := strings.TrimSpace(raw)
	if oid, err := bson.ObjectIDFromHex(text); err == nil && len(text) == 24 {
		return oid
	}
	switch strings.ToLower(text) {
	case "true":
		return true
	case "false":
		return false
	}
	if i, err := strconv.ParseInt(text, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(text, 64); err == nil && !strings.ContainsAny(text, "xXnN") {
		return f
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, text); err == nil {
			return bson.NewDateTimeFromTime(t)
		}
	}
	return raw
}
