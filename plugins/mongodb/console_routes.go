package mongodb

import (
	"context"
	"sort"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	maxCompletionCollections = 500
	completionTimeout        = 3 * time.Second
)

var shellSnippets = []sqldb.CompletionItem{
	{Label: "find({})", Type: "method", Detail: "collection method", Apply: "find({})"},
	{Label: "findOne({})", Type: "method", Detail: "collection method", Apply: "findOne({})"},
	{Label: "aggregate([])", Type: "method", Detail: "collection method", Apply: "aggregate([])"},
	{Label: "countDocuments({})", Type: "method", Detail: "collection method", Apply: "countDocuments({})"},
	{Label: "estimatedDocumentCount()", Type: "method", Detail: "collection method", Apply: "estimatedDocumentCount()"},
	{Label: "distinct(\"field\", {})", Type: "method", Detail: "collection method", Apply: "distinct(\"field\", {})"},
	{Label: "insertOne({})", Type: "method", Detail: "collection method", Apply: "insertOne({})"},
	{Label: "insertMany([])", Type: "method", Detail: "collection method", Apply: "insertMany([])"},
	{Label: "updateOne({}, { $set: {} })", Type: "method", Detail: "collection method", Apply: "updateOne({}, { $set: {} })"},
	{Label: "updateMany({}, { $set: {} })", Type: "method", Detail: "collection method", Apply: "updateMany({}, { $set: {} })"},
	{Label: "replaceOne({}, {})", Type: "method", Detail: "collection method", Apply: "replaceOne({}, {})"},
	{Label: "deleteOne({})", Type: "method", Detail: "collection method", Apply: "deleteOne({})"},
	{Label: "deleteMany({})", Type: "method", Detail: "collection method", Apply: "deleteMany({})"},
	{Label: "createIndex({ field: 1 })", Type: "method", Detail: "collection method", Apply: "createIndex({ field: 1 })"},
	{Label: "getIndexes()", Type: "method", Detail: "collection method", Apply: "getIndexes()"},
	{Label: "sort({})", Type: "method", Detail: "cursor", Apply: "sort({})"},
	{Label: "limit(50)", Type: "method", Detail: "cursor", Apply: "limit(50)"},
	{Label: "skip(0)", Type: "method", Detail: "cursor", Apply: "skip(0)"},
	{Label: "show dbs", Type: "keyword", Apply: "show dbs"},
	{Label: "show collections", Type: "keyword", Apply: "show collections"},
	{Label: "db.stats()", Type: "function", Detail: "database", Apply: "db.stats()"},
	{Label: "db.getCollectionNames()", Type: "function", Detail: "database", Apply: "db.getCollectionNames()"},
	{Label: "db.runCommand({ ping: 1 })", Type: "function", Detail: "database", Apply: "db.runCommand({ ping: 1 })"},
}

// completionRoute offers shell snippets plus db.<collection> for each
// collection of the console's database.
func completionRoute(rc *plugin.RequestContext) (any, error) {
	items := append([]sqldb.CompletionItem(nil), shellSnippets...)
	s, err := mongoSession(rc)
	if err != nil {
		return items, nil
	}
	database, err := consoleDatabase(rc, s)
	if err != nil || database == "" {
		return items, nil
	}
	ctx, cancel := context.WithTimeout(rc.Ctx, completionTimeout)
	defer cancel()
	names, err := s.client.Database(database).ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return items, nil
	}
	sort.Strings(names)
	if len(names) > maxCompletionCollections {
		names = names[:maxCompletionCollections]
	}
	for _, name := range names {
		items = append(items, sqldb.CompletionItem{Label: "db." + name, Type: "table", Detail: database, Apply: collectionRef(name)})
	}
	return items, nil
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
