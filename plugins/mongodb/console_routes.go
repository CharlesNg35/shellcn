package mongodb

import (
	"context"
	"sort"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	maxCompletionCollections = 500
	completionTimeout        = 3 * time.Second
)

func method(name, apply, detail string, params ...string) plugin.CompletionItem {
	return plugin.CompletionItem{
		Label: name, Kind: plugin.CompletionMethod, Detail: detail, Apply: apply,
		Signatures: []plugin.CompletionSignature{{Params: append([]string{}, params...)}},
	}
}

func operator(name, info string) plugin.CompletionItem {
	return plugin.CompletionItem{Label: name, Kind: plugin.CompletionKeyword, Detail: "operator", Info: info}
}

var shellCatalog = []plugin.CompletionItem{
	method("find", "find({})", "collection", "filter", "projection"),
	method("findOne", "findOne({})", "collection", "filter", "projection"),
	method("aggregate", "aggregate([])", "collection", "pipeline", "options"),
	method("countDocuments", "countDocuments({})", "collection", "filter", "options"),
	method("estimatedDocumentCount", "estimatedDocumentCount()", "collection"),
	method("distinct", "distinct(\"field\", {})", "collection", "field", "filter"),
	method("insertOne", "insertOne({})", "collection", "document"),
	method("insertMany", "insertMany([])", "collection", "documents"),
	method("updateOne", "updateOne({}, { $set: {} })", "collection", "filter", "update", "options"),
	method("updateMany", "updateMany({}, { $set: {} })", "collection", "filter", "update", "options"),
	method("replaceOne", "replaceOne({}, {})", "collection", "filter", "replacement", "options"),
	method("deleteOne", "deleteOne({})", "collection", "filter"),
	method("deleteMany", "deleteMany({})", "collection", "filter"),
	method("createIndex", "createIndex({ field: 1 })", "collection", "keys", "options"),
	method("getIndexes", "getIndexes()", "collection"),
	method("explain", "explain()", "cursor", "verbosity"),
	method("sort", "sort({})", "cursor", "sort"),
	method("limit", "limit(50)", "cursor", "n"),
	method("skip", "skip(0)", "cursor", "n"),
	method("projection", "projection({})", "cursor", "projection"),
	{Label: "show dbs", Kind: plugin.CompletionSnippet, Apply: "show dbs"},
	{Label: "show collections", Kind: plugin.CompletionSnippet, Apply: "show collections"},
	{Label: "db.stats", Kind: plugin.CompletionFunction, Detail: "database", Apply: "db.stats()", Signatures: []plugin.CompletionSignature{{Params: []string{}}}},
	{Label: "db.getCollectionNames", Kind: plugin.CompletionFunction, Detail: "database", Apply: "db.getCollectionNames()", Signatures: []plugin.CompletionSignature{{Params: []string{}}}},
	{Label: "db.runCommand", Kind: plugin.CompletionFunction, Detail: "database", Apply: "db.runCommand({ ping: 1 })", Signatures: []plugin.CompletionSignature{{Params: []string{"command"}}}},
	operator("$match", "Stage: keep documents matching a filter"),
	operator("$project", "Stage: reshape documents"),
	operator("$group", "Stage: group by _id and accumulate"),
	operator("$sort", "Stage: order documents"),
	operator("$limit", "Stage: first n documents"),
	operator("$skip", "Stage: skip n documents"),
	operator("$unwind", "Stage: one document per array element"),
	operator("$lookup", "Stage: join another collection"),
	operator("$addFields", "Stage: add computed fields"),
	operator("$set", "Stage or update: set fields"),
	operator("$unset", "Stage or update: remove fields"),
	operator("$count", "Stage: count documents into a field"),
	operator("$facet", "Stage: several pipelines on the same input"),
	operator("$sample", "Stage: random documents"),
	operator("$eq", "Equal to"),
	operator("$ne", "Not equal to"),
	operator("$gt", "Greater than"),
	operator("$gte", "Greater than or equal to"),
	operator("$lt", "Less than"),
	operator("$lte", "Less than or equal to"),
	operator("$in", "In an array of values"),
	operator("$nin", "Not in an array of values"),
	operator("$exists", "Field is present"),
	operator("$regex", "Matches a regular expression"),
	operator("$and", "All clauses match"),
	operator("$or", "Any clause matches"),
	operator("$sum", "Accumulator: sum"),
	operator("$avg", "Accumulator: average"),
	operator("$push", "Accumulator or update: append to an array"),
	operator("$inc", "Update: increment a number"),
}

// completionRoute offers the shell's methods and operators plus
// db.<collection> for each collection of the console's database.
func completionRoute(rc *plugin.RequestContext) (any, error) {
	cat := plugin.CompletionCatalog{Items: append([]plugin.CompletionItem(nil), shellCatalog...)}
	s, err := mongoSession(rc)
	if err != nil {
		return cat, nil
	}
	database, err := consoleDatabase(rc, s)
	if err != nil || database == "" {
		return cat, nil
	}
	cat.DefaultNamespace = database
	ctx, cancel := context.WithTimeout(rc.Ctx, completionTimeout)
	defer cancel()
	names, err := s.client.Database(database).ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return cat, nil
	}
	sort.Strings(names)
	if len(names) > maxCompletionCollections {
		names = names[:maxCompletionCollections]
		cat.Truncated = true
	}
	for _, name := range names {
		cat.Items = append(cat.Items, plugin.CompletionItem{Label: "db." + name, Kind: plugin.CompletionTable, Detail: "collection", Apply: collectionRef(name)})
	}
	return cat, nil
}

// collectionRef is how the shell names a collection: db.name, or
// db["name"] when the name is not a plain identifier.
func collectionRef(name string) string {
	for i, r := range name {
		if (!isIdentPart(r) && (r != '.' || i == 0)) || (i == 0 && !isIdentStart(r)) {
			return "db[" + strconv.Quote(name) + "]"
		}
	}
	return "db." + name
}

// consoleDatabases lists the databases a console can run in, the
// connection's default database first.
func consoleDatabases(rc *plugin.RequestContext) (any, error) {
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := databaseRows(rc.Ctx, s)
	if err != nil {
		return nil, err
	}
	items := make([]plugin.Option, 0, len(rows)+1)
	if s.opts.Database != "" {
		items = append(items, plugin.Option{Label: s.opts.Database, Value: s.opts.Database})
	}
	for _, r := range rows {
		name, _ := r["name"].(string)
		if name == "" || name == s.opts.Database {
			continue
		}
		items = append(items, plugin.Option{Label: name, Value: name})
	}
	total := len(items)
	return plugin.Page[plugin.Option]{Items: items, Total: &total}, nil
}
