package mongodb

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func listDocuments(rc *plugin.RequestContext) (any, error) {
	database, collection, err := collectionIdent(rc)
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	search, err := filterDocument(req.Search())
	if err != nil {
		return nil, err
	}
	where, err := whereDocument(req.Where)
	if err != nil {
		return nil, err
	}
	order, err := sortDocument(req.Sort)
	if err != nil {
		return nil, err
	}
	filter := andFilters(search, where)
	if err := readOnlyQuery(s, filter); err != nil {
		return nil, err
	}
	limit := req.Limit
	if limit > s.opts.DocumentLimit {
		limit = s.opts.DocumentLimit
	}
	// Without an explicit sort the page walks _id ascending, so following
	// "load more" is a keyset range instead of an O(offset) skip. A paginator
	// jump lands on a plain offset and still falls back to a bounded skip.
	keyset := len(req.Sort) == 0
	query, offset := filter, 0
	findOpts := options.Find().SetLimit(int64(limit) + 1)
	if keyset {
		findOpts.SetSort(bson.D{{Key: "_id", Value: 1}})
	} else {
		findOpts.SetSort(order)
	}
	if keyset && strings.HasPrefix(req.Cursor, documentCursorPrefix) {
		after, err := decodeDocumentCursor(req.Cursor)
		if err != nil {
			return nil, err
		}
		query = afterIDFilter(filter, after)
		if err := readOnlyQuery(s, query); err != nil {
			return nil, err
		}
	} else {
		if offset, err = plugin.OffsetCursor(req.Cursor); err != nil {
			return nil, err
		}
		findOpts.SetSkip(int64(offset))
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	coll := s.client.Database(database).Collection(collection)
	cur, err := coll.Find(ctx, query, findOpts)
	if err != nil {
		return nil, mongoErr(err)
	}
	var docs []bson.M
	if err := cur.All(ctx, &docs); err != nil {
		return nil, mongoErr(err)
	}
	more := len(docs) > limit
	if more {
		docs = docs[:limit]
	}
	rows := make([]plugin.TableRow, 0, len(docs))
	for _, doc := range docs {
		item, err := documentRow(database, collection, doc)
		if err != nil {
			return nil, err
		}
		rows = append(rows, item)
	}
	next := ""
	if more {
		if keyset {
			if next, err = encodeDocumentCursor(docs[len(docs)-1]["_id"]); err != nil {
				return nil, err
			}
		} else {
			next = strconv.Itoa(offset + len(rows))
		}
	}
	total, err := documentTotal(ctx, coll, filter, exactCount(rc))
	if err != nil {
		return nil, err
	}
	return plugin.Page[plugin.TableRow]{Items: rows, NextCursor: next, Total: total}, nil
}

// documentTotal keeps the grid poller off full-collection scans: an unfiltered
// listing reads the O(1) metadata estimate, a filtered one reports no total and
// lets the client fall back to the row count unless an exact count is asked for.
func documentTotal(ctx context.Context, coll *mongo.Collection, filter bson.M, exact bool) (*int, error) {
	if exact {
		counted, err := coll.CountDocuments(ctx, filter)
		if err != nil {
			return nil, mongoErr(err)
		}
		total := int(counted)
		return &total, nil
	}
	if len(filter) > 0 {
		return nil, nil
	}
	estimated, err := coll.EstimatedDocumentCount(ctx)
	if err != nil {
		return nil, mongoErr(err)
	}
	total := int(estimated)
	return &total, nil
}

func exactCount(rc *plugin.RequestContext) bool {
	return strings.EqualFold(strings.TrimSpace(rc.Query().Get("count")), "exact")
}

func afterIDFilter(filter bson.M, after any) bson.M {
	page := bson.M{"_id": bson.M{"$gt": after}}
	if len(filter) == 0 {
		return page
	}
	return bson.M{"$and": []any{filter, page}}
}

const documentCursorPrefix = "id:"

func encodeDocumentCursor(id any) (string, error) {
	raw, err := bson.MarshalExtJSON(bson.M{"_id": id}, true, false)
	if err != nil {
		return "", err
	}
	return documentCursorPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func decodeDocumentCursor(raw string) (any, error) {
	invalid := fmt.Errorf("%w: cursor is invalid", plugin.ErrInvalidInput)
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, documentCursorPrefix))
	if err != nil {
		return nil, invalid
	}
	doc, err := parseExtJSON(string(data))
	if err != nil {
		return nil, invalid
	}
	id, ok := doc["_id"]
	if !ok {
		return nil, invalid
	}
	return id, nil
}

func readDocument(rc *plugin.RequestContext) (any, error) {
	database, collection, filter, err := documentFilter(rc.Param("id"))
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	if err := readOnlyQuery(s, filter); err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	var doc bson.D
	if err := s.client.Database(database).Collection(collection).FindOne(ctx, filter).Decode(&doc); err != nil {
		return nil, mongoErr(err)
	}
	return displayDocument(doc)
}

// readDocumentSource returns the document as type-preserving Extended JSON
// text for the editor, so saving it back never changes a field's BSON type.
func readDocumentSource(rc *plugin.RequestContext) (any, error) {
	database, collection, filter, err := documentFilter(rc.Param("id"))
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	if err := readOnlyQuery(s, filter); err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	var doc bson.D
	if err := s.client.Database(database).Collection(collection).FindOne(ctx, filter).Decode(&doc); err != nil {
		return nil, mongoErr(err)
	}
	return editableExtJSON(doc)
}

func createDocument(rc *plugin.RequestContext) (any, error) {
	database, collection, err := collectionIdent(rc)
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var req struct {
		Document json.RawMessage `json:"document"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	text, err := documentText(req.Document)
	if err != nil {
		return nil, err
	}
	doc, err := parseDocument(text)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	res, err := s.client.Database(database).Collection(collection).InsertOne(ctx, doc)
	if err != nil {
		return nil, mongoErr(err)
	}
	return map[string]any{"ok": true, "id": fmt.Sprint(res.InsertedID)}, nil
}

// documentText takes a create body's document either as Extended JSON text or
// as an inline object, keeping the object's original bytes so big integers and
// Extended JSON wrappers are not rounded through float64.
func documentText(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", fmt.Errorf("%w: document is required", plugin.ErrInvalidInput)
	}
	if raw[0] != '"' {
		return string(raw), nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return "", fmt.Errorf("%w: document must be JSON", plugin.ErrInvalidInput)
	}
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("%w: document is required", plugin.ErrInvalidInput)
	}
	return text, nil
}

func updateDocument(rc *plugin.RequestContext) (any, error) {
	database, collection, filter, err := documentFilter(rc.Param("id"))
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var req struct {
		Content  string `json:"content" validate:"required"`
		Original string `json:"original"`
		Force    bool   `json:"force"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	doc, err := parseDocument(req.Content)
	if err != nil {
		return nil, err
	}
	if lookup(doc, "_id") == nil {
		doc = append(bson.D{{Key: "_id", Value: filter[0].Value}}, doc...)
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	coll := s.client.Database(database).Collection(collection)
	match := filter
	if req.Original != "" && !req.Force {
		original, err := parseDocument(req.Original)
		if err != nil {
			return nil, err
		}
		original = append(bson.D{{Key: "_id", Value: filter[0].Value}}, withoutID(original)...)
		if changed, err := changedSinceLoad(ctx, coll, filter, original); err != nil || changed {
			return nil, err
		}
		match = unchangedFilter(filter, original)
	}
	res, err := replaceDocument(ctx, coll, match, doc)
	if err != nil {
		return nil, mongoErr(err)
	}
	if res.MatchedCount == 0 {
		if n, err := coll.CountDocuments(ctx, filter); err == nil && n > 0 {
			return nil, errDocumentChanged
		}
		return nil, plugin.ErrNotFound
	}
	return actionResult{OK: true}, nil
}

// replaceDocument replaces the matched document. A replacement cannot carry
// $-prefixed top-level fields, so a document with one is written through an
// update pipeline, where $literal keeps the names as data.
func replaceDocument(ctx context.Context, coll *mongo.Collection, match, doc bson.D) (*mongo.UpdateResult, error) {
	for _, e := range doc {
		if strings.HasPrefix(e.Key, "$") {
			return coll.UpdateOne(ctx, match, mongo.Pipeline{{{Key: "$replaceWith", Value: bson.D{{Key: "$literal", Value: doc}}}}})
		}
	}
	return coll.ReplaceOne(ctx, match, doc)
}

var errDocumentChanged = fmt.Errorf("%w: the document changed on the server since it was loaded; reload it, compare, or overwrite", plugin.ErrConflict)

// changedSinceLoad compares the stored document with the loaded one as
// canonical Extended JSON, which tells numeric types apart (1 vs 1.0 vs
// NumberLong(1)) and sees added or removed fields.
func changedSinceLoad(ctx context.Context, coll *mongo.Collection, filter, original bson.D) (bool, error) {
	var live bson.D
	if err := coll.FindOne(ctx, filter).Decode(&live); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return false, plugin.ErrNotFound
		}
		return false, mongoErr(err)
	}
	liveJSON, err := bson.MarshalExtJSON(live, true, false)
	if err != nil {
		return false, err
	}
	originalJSON, err := bson.MarshalExtJSON(original, true, false)
	if err != nil {
		return false, err
	}
	if string(liveJSON) != string(originalJSON) {
		return true, errDocumentChanged
	}
	return false, nil
}

// unchangedFilter matches the document only while it still equals the loaded
// one as a whole, so a change between the check and the replace is caught too.
// $literal keeps string values such as "$x" from being read as field paths.
func unchangedFilter(filter, original bson.D) bson.D {
	return append(filter[:len(filter):len(filter)], bson.E{Key: "$expr", Value: bson.D{{Key: "$eq", Value: bson.A{"$$ROOT", bson.D{{Key: "$literal", Value: original}}}}}})
}

func withoutID(doc bson.D) bson.D {
	out := make(bson.D, 0, len(doc))
	for _, e := range doc {
		if e.Key != "_id" {
			out = append(out, e)
		}
	}
	return out
}

func deleteDocument(rc *plugin.RequestContext) (any, error) {
	database, collection, filter, err := documentFilter(rc.Param("id"))
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	res, err := s.client.Database(database).Collection(collection).DeleteOne(ctx, filter)
	if err != nil {
		return nil, mongoErr(err)
	}
	if res.DeletedCount == 0 {
		return nil, plugin.ErrNotFound
	}
	return actionResult{OK: true}, nil
}

func requestDocument(value any) (bson.M, error) {
	if s, ok := value.(string); ok {
		return parseExtJSON(s)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("%w: document must be JSON", plugin.ErrInvalidInput)
	}
	return parseExtJSON(string(raw))
}

func parseExtJSON(raw string) (bson.M, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: document is empty", plugin.ErrInvalidInput)
	}
	if err := checkNesting(raw); err != nil {
		return nil, err
	}
	var doc bson.M
	if err := bson.UnmarshalExtJSON([]byte(raw), false, &doc); err != nil {
		return nil, fmt.Errorf("%w: invalid MongoDB Extended JSON: %w", plugin.ErrInvalidInput, err)
	}
	return doc, nil
}

func filterDocument(raw string) (bson.M, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return bson.M{}, nil
	}
	if strings.HasPrefix(raw, "{") {
		return parseExtJSON(raw)
	}
	if oid, err := bson.ObjectIDFromHex(raw); err == nil {
		return bson.M{"_id": oid}, nil
	}
	return bson.M{}, nil
}

type documentIdentity struct {
	Database   string `json:"database"`
	Collection string `json:"collection"`
	ID         any    `json:"id"`
}

func encodeDocumentID(database, collection string, id any) (string, error) {
	rawID, err := bson.MarshalExtJSON(bson.M{"_id": id}, false, false)
	if err != nil {
		return "", err
	}
	identity := documentIdentity{Database: database, Collection: collection, ID: json.RawMessage(rawID)}
	raw, err := json.Marshal(identity)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func documentFilter(encoded string) (string, string, bson.D, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", "", nil, fmt.Errorf("%w: document id is invalid", plugin.ErrInvalidInput)
	}
	var identity struct {
		Database   string          `json:"database"`
		Collection string          `json:"collection"`
		ID         json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(raw, &identity); err != nil {
		return "", "", nil, fmt.Errorf("%w: document id is invalid", plugin.ErrInvalidInput)
	}
	database, err := safeName(identity.Database, "database")
	if err != nil {
		return "", "", nil, err
	}
	collection, err := safeName(identity.Collection, "collection")
	if err != nil {
		return "", "", nil, err
	}
	idDoc, err := parseExtJSON(string(identity.ID))
	if err != nil {
		return "", "", nil, err
	}
	id, ok := idDoc["_id"]
	if !ok {
		return "", "", nil, fmt.Errorf("%w: document id is invalid", plugin.ErrInvalidInput)
	}
	return database, collection, bson.D{{Key: "_id", Value: id}}, nil
}

func idLabel(id any) string {
	switch v := id.(type) {
	case bson.ObjectID:
		return v.Hex()
	case bson.Binary:
		if display, ok := sqldb.FormatBinaryID("_id", v.Data); ok {
			return display
		}
	case bson.A:
		if raw, ok := byteSlice([]any(v)); ok {
			if display, ok := sqldb.FormatBinaryID("_id", raw); ok {
				return display
			}
		}
	case []any:
		if raw, ok := byteSlice(v); ok {
			if display, ok := sqldb.FormatBinaryID("_id", raw); ok {
				return display
			}
		}
	default:
		return fmt.Sprint(v)
	}
	return fmt.Sprint(id)
}
