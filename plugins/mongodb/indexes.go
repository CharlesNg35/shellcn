package mongodb

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func listIndexes(rc *plugin.RequestContext) (any, error) {
	database, collection, err := collectionIdent(rc)
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := indexRows(rc.Ctx, s, database, collection)
	if err != nil {
		return nil, err
	}
	return plugin.PageRows(rc, rows)
}

func indexRows(ctx context.Context, s *Session, database, collection string) ([]plugin.TableRow, error) {
	ctx, cancel := commandContext(ctx, s)
	defer cancel()
	cur, err := s.client.Database(database).Collection(collection).Indexes().List(ctx)
	if err != nil {
		return nil, mongoErr(err)
	}
	var indexes []bson.M
	if err := cur.All(ctx, &indexes); err != nil {
		return nil, mongoErr(err)
	}
	rows := make([]plugin.TableRow, 0, len(indexes))
	for _, idx := range indexes {
		name := fmt.Sprint(idx["name"])
		properties := mongoIndexProperties(idx)
		rows = append(rows, plugin.TableRow{
			"database":    database,
			"collection":  collection,
			"name":        name,
			"keys":        compactJSON(idx["key"]),
			"type":        mongoIndexType(idx["key"]),
			"unique":      boolField(idx["unique"]),
			"sparse":      boolField(idx["sparse"]),
			"hidden":      boolField(idx["hidden"]),
			"ttl":         numberValue(idx["expireAfterSeconds"]),
			"properties":  strings.Join(properties, ", "),
			"status":      mongoIndexStatus(name, properties),
			plugin.RowRef: plugin.ResourceIdentity{Kind: "index", Namespace: database, Scope: collection, Name: name, UID: database + "." + collection + "." + name},
		})
	}
	return rows, nil
}

func mongoIndexStatus(name string, properties []string) string {
	if name == "_id_" {
		return "primary"
	}
	for _, property := range properties {
		if property == "hidden" {
			return "hidden"
		}
	}
	return "ready"
}

func mongoIndexProperties(idx bson.M) []string {
	props := []string{}
	if boolField(idx["unique"]) {
		props = append(props, "unique")
	}
	if boolField(idx["sparse"]) {
		props = append(props, "sparse")
	}
	if boolField(idx["hidden"]) {
		props = append(props, "hidden")
	}
	if _, ok := idx["partialFilterExpression"]; ok {
		props = append(props, "partial")
	}
	if _, ok := idx["expireAfterSeconds"]; ok {
		props = append(props, "ttl")
	}
	return props
}

func mongoIndexType(keys any) string {
	values := []any{}
	switch doc := keys.(type) {
	case bson.M:
		for _, value := range doc {
			values = append(values, value)
		}
	case bson.D:
		for _, elem := range doc {
			values = append(values, elem.Value)
		}
	default:
		return "regular"
	}
	for _, value := range values {
		switch fmt.Sprint(value) {
		case "text":
			return "text"
		case "hashed":
			return "hashed"
		case "2dsphere", "2d", "geoHaystack":
			return "geospatial"
		}
	}
	return "regular"
}

func createIndex(rc *plugin.RequestContext) (any, error) {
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
		Keys               any    `json:"keys" validate:"required"`
		Name               string `json:"name"`
		Unique             bool   `json:"unique"`
		Sparse             bool   `json:"sparse"`
		Hidden             bool   `json:"hidden"`
		TTL                bool   `json:"ttl"`
		ExpireAfterSeconds int32  `json:"expire_after_seconds"`
		Partial            bool   `json:"partial"`
		PartialFilter      any    `json:"partial_filter"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	keys, err := indexKeys(req.Keys)
	if err != nil {
		return nil, err
	}
	opts := options.Index().SetUnique(req.Unique).SetSparse(req.Sparse)
	if name := strings.TrimSpace(req.Name); name != "" {
		if _, err := safeName(name, "index"); err != nil {
			return nil, err
		}
		opts.SetName(name)
	}
	if req.Hidden {
		opts.SetHidden(true)
	}
	if req.TTL {
		if req.ExpireAfterSeconds <= 0 {
			return nil, fmt.Errorf("%w: expire after seconds must be greater than zero", plugin.ErrInvalidInput)
		}
		opts.SetExpireAfterSeconds(req.ExpireAfterSeconds)
	}
	if req.Partial {
		filter, err := requestDocument(req.PartialFilter)
		if err != nil {
			return nil, fmt.Errorf("%w: partial filter must be a MongoDB Extended JSON document", plugin.ErrInvalidInput)
		}
		opts.SetPartialFilterExpression(filter)
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	if _, err := s.client.Database(database).Collection(collection).Indexes().CreateOne(ctx, mongo.IndexModel{Keys: keys, Options: opts}); err != nil {
		return nil, mongoErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropIndex(rc *plugin.RequestContext) (any, error) {
	database, collection, err := collectionIdent(rc)
	if err != nil {
		return nil, err
	}
	name, err := safeName(rc.Param("name"), "index")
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
	if err := s.client.Database(database).Collection(collection).Indexes().DropOne(ctx, name); err != nil {
		return nil, mongoErr(err)
	}
	return actionResult{OK: true}, nil
}

// indexKeys parses a field-to-direction map into an ordered key document, so a
// compound index keeps the field order the user wrote.
func indexKeys(value any) (bson.D, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("%w: index keys must be a JSON object", plugin.ErrInvalidInput)
	}
	if err := checkNesting(string(raw)); err != nil {
		return nil, err
	}
	var keys bson.D
	if err := bson.UnmarshalExtJSON(raw, false, &keys); err != nil || len(keys) == 0 {
		return nil, fmt.Errorf("%w: index keys must be a non-empty field-to-direction map", plugin.ErrInvalidInput)
	}
	return keys, nil
}
