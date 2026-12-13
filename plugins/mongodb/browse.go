package mongodb

import (
	"context"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func treeDatabases(rc *plugin.RequestContext) (any, error) {
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := databaseRows(rc.Ctx, s)
	if err != nil {
		return nil, err
	}
	page, err := plugin.PageRows(rc, rows)
	if err != nil {
		return nil, err
	}
	nodes := make([]plugin.TreeNode, 0, len(page.Items))
	for _, item := range page.Items {
		name := fmt.Sprint(item["name"])
		ref := plugin.ResourceIdentity{Kind: "database", Name: name, UID: name}
		nodes = append(nodes, plugin.TreeNode{
			Key:            "database:" + name,
			Label:          name,
			Icon:           plugin.Lucide("database"),
			Ref:            &ref,
			ChildrenSource: &plugin.DataSource{RouteID: "mongodb.collections.tree", Params: map[string]string{"database": name}},
		})
	}
	return plugin.Page[plugin.TreeNode]{Items: nodes, NextCursor: page.NextCursor, Total: page.Total}, nil
}

func treeCollections(rc *plugin.RequestContext) (any, error) {
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := collectionCatalogRows(rc.Ctx, s, strings.TrimSpace(rc.Query().Get("p.database")))
	if err != nil {
		return nil, err
	}
	page, err := plugin.PageRows(rc, rows)
	if err != nil {
		return nil, err
	}
	nodes := make([]plugin.TreeNode, 0, len(page.Items))
	for _, item := range page.Items {
		name, database := fmt.Sprint(item["name"]), fmt.Sprint(item["database"])
		ref := plugin.ResourceIdentity{Kind: "collection", Namespace: database, Name: name, UID: database + "." + name}
		nodes = append(nodes, plugin.TreeNode{Key: "collection:" + ref.UID, Label: name, Icon: plugin.Lucide("folder"), Ref: &ref, Leaf: true})
	}
	return plugin.Page[plugin.TreeNode]{Items: nodes, NextCursor: page.NextCursor, Total: page.Total}, nil
}

func listDatabases(rc *plugin.RequestContext) (any, error) {
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := databaseRows(rc.Ctx, s)
	if err != nil {
		return nil, err
	}
	return plugin.PageRows(rc, rows)
}

func databaseRows(ctx context.Context, s *Session) ([]plugin.TableRow, error) {
	ctx, cancel := commandContext(ctx, s)
	defer cancel()
	result, err := s.client.ListDatabases(ctx, bson.D{})
	if err != nil {
		return nil, mongoErr(err)
	}
	rows := make([]plugin.TableRow, 0, len(result.Databases))
	for _, db := range result.Databases {
		if isInternalDatabase(db.Name) {
			continue
		}
		rows = append(rows, plugin.TableRow{
			"name":        db.Name,
			"size":        db.SizeOnDisk,
			"empty":       db.Empty,
			plugin.RowRef: plugin.ResourceIdentity{Kind: "database", Name: db.Name, UID: db.Name},
		})
	}
	return rows, nil
}

func databaseOverview(rc *plugin.RequestContext) (any, error) {
	database, err := safeName(rc.Param("database"), "database")
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	var stats bson.M
	if err := s.client.Database(database).RunCommand(ctx, bson.D{{Key: "dbStats", Value: 1}}).Decode(&stats); err != nil {
		return nil, mongoErr(err)
	}
	return displayDocument(stats)
}

func listCollections(rc *plugin.RequestContext) (any, error) {
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	database := strings.TrimSpace(rc.Query().Get("p.database"))
	// Ordering by a storage counter is the one case that needs every row's
	// stats; everything else reads them for the page that is actually returned.
	if sortsByStats(req.Sort) {
		rows, err := collectionRows(rc.Ctx, s, database)
		if err != nil {
			return nil, err
		}
		return plugin.PageRows(rc, rows)
	}
	rows, err := collectionCatalogRows(rc.Ctx, s, database)
	if err != nil {
		return nil, err
	}
	page, err := plugin.PageRows(rc, rows)
	if err != nil {
		return nil, err
	}
	attachCollectionPageStats(rc.Ctx, s, page.Items)
	return page, nil
}

func sortsByStats(keys []plugin.SortKey) bool {
	return len(keys) > 0 && (keys[0].Field == "count" || keys[0].Field == "size")
}

// maxCatalogRows caps how many collections an unscoped listing enumerates so a
// cluster with a runaway catalog cannot be materialized in one request.
const maxCatalogRows = 20000

func collectionRows(ctx context.Context, s *Session, database string) ([]plugin.TableRow, error) {
	ctx, cancel := commandContext(ctx, s)
	defer cancel()
	rows, err := catalogRows(ctx, s, database)
	if err != nil {
		return nil, err
	}
	attachCollectionStats(ctx, s, rows)
	return rows, nil
}

// collectionCatalogRows lists collections without their per-collection storage
// stats, so callers pay one round trip per database instead of one per collection.
func collectionCatalogRows(ctx context.Context, s *Session, database string) ([]plugin.TableRow, error) {
	ctx, cancel := commandContext(ctx, s)
	defer cancel()
	return catalogRows(ctx, s, database)
}

func catalogRows(ctx context.Context, s *Session, database string) ([]plugin.TableRow, error) {
	databases := []string{database}
	if database == "" {
		list, err := s.client.ListDatabaseNames(ctx, bson.D{})
		if err != nil {
			return nil, mongoErr(err)
		}
		databases = list
	}
	rows := []plugin.TableRow{}
	for _, dbName := range databases {
		if dbName == "" || isInternalDatabase(dbName) {
			continue
		}
		if _, err := safeName(dbName, "database"); err != nil {
			return nil, err
		}
		cur, err := s.client.Database(dbName).ListCollections(ctx, bson.D{}, options.ListCollections().SetNameOnly(true))
		if err != nil {
			return nil, mongoErr(err)
		}
		var collections []bson.M
		if err := cur.All(ctx, &collections); err != nil {
			return nil, mongoErr(err)
		}
		for _, coll := range collections {
			name := fmt.Sprint(coll["name"])
			if name == "" || strings.HasPrefix(name, "system.") {
				continue
			}
			rows = append(rows, plugin.TableRow{
				"name":        name,
				"database":    dbName,
				"type":        fmt.Sprint(coll["type"]),
				"status":      "ready",
				plugin.RowRef: plugin.ResourceIdentity{Kind: "collection", Namespace: dbName, Name: name, UID: dbName + "." + name},
			})
		}
		if len(rows) >= maxCatalogRows {
			return rows[:maxCatalogRows], nil
		}
	}
	return rows, nil
}

func attachCollectionPageStats(ctx context.Context, s *Session, rows []plugin.TableRow) {
	if len(rows) == 0 {
		return
	}
	ctx, cancel := commandContext(ctx, s)
	defer cancel()
	attachCollectionStats(ctx, s, rows)
}

func attachCollectionStats(ctx context.Context, s *Session, rows []plugin.TableRow) {
	for _, row := range rows {
		database, name := fmt.Sprint(row["database"]), fmt.Sprint(row["name"])
		count, size := collectionStorageStats(ctx, s.client.Database(database), name)
		row["count"], row["size"] = count, size
	}
}

// collectionStorageStats reads the cached WiredTiger counters in one round trip;
// $collStats is a metadata read, unlike a counting aggregation.
func collectionStorageStats(ctx context.Context, db *mongo.Database, collection string) (int64, int64) {
	cur, err := db.Collection(collection).Aggregate(ctx, mongo.Pipeline{{{Key: "$collStats", Value: bson.M{"storageStats": bson.M{}}}}})
	if err != nil {
		return 0, 0
	}
	defer func() { _ = cur.Close(ctx) }()
	if !cur.Next(ctx) {
		return 0, 0
	}
	var doc bson.M
	if err := cur.Decode(&doc); err != nil {
		return 0, 0
	}
	stats, _ := doc["storageStats"].(bson.M)
	return numberValue(stats["count"]), numberValue(stats["size"])
}

func collectionStats(rc *plugin.RequestContext) (any, error) {
	database, collection, err := collectionIdent(rc)
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	var stats bson.M
	if err := s.client.Database(database).RunCommand(ctx, bson.D{{Key: "collStats", Value: collection}}).Decode(&stats); err != nil {
		return nil, mongoErr(err)
	}
	return displayDocument(stats)
}

func collectionValidation(rc *plugin.RequestContext) (any, error) {
	database, collection, err := collectionIdent(rc)
	if err != nil {
		return nil, err
	}
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	cur, err := s.client.Database(database).ListCollections(ctx, bson.D{{Key: "name", Value: collection}})
	if err != nil {
		return nil, mongoErr(err)
	}
	var collections []bson.M
	if err := cur.All(ctx, &collections); err != nil {
		return nil, mongoErr(err)
	}
	if len(collections) == 0 {
		return nil, plugin.ErrNotFound
	}
	optionsDoc, _ := collections[0]["options"].(bson.M)
	out := bson.M{
		"validationAction": "error",
		"validationLevel":  "strict",
		"validator":        bson.M{},
	}
	for _, key := range []string{"validationAction", "validationLevel", "validator"} {
		if value, ok := optionsDoc[key]; ok {
			out[key] = value
		}
	}
	return displayDocument(out)
}

func createDatabase(rc *plugin.RequestContext) (any, error) {
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var req struct {
		Name       string `json:"name" validate:"required"`
		Collection string `json:"collection" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	database, err := safeName(req.Name, "database")
	if err != nil {
		return nil, err
	}
	collection, err := safeName(req.Collection, "collection")
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	// MongoDB has no standalone "create database"; the database springs into
	// existence with its first collection.
	if err := s.client.Database(database).CreateCollection(ctx, collection); err != nil {
		return nil, mongoErr(err)
	}
	return actionResult{OK: true}, nil
}

func createCollection(rc *plugin.RequestContext) (any, error) {
	s, err := mongoSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, err := safeName(rc.Param("database"), "database")
	if err != nil {
		return nil, err
	}
	var req struct {
		Name   string `json:"name" validate:"required"`
		Capped bool   `json:"capped"`
		Size   int64  `json:"size"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	collection, err := safeName(req.Name, "collection")
	if err != nil {
		return nil, err
	}
	opts := options.CreateCollection()
	if req.Capped {
		opts.SetCapped(true)
		if req.Size > 0 {
			opts.SetSizeInBytes(req.Size)
		}
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	if err := s.client.Database(database).CreateCollection(ctx, collection, opts); err != nil {
		return nil, mongoErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropCollection(rc *plugin.RequestContext) (any, error) {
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
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	if err := s.client.Database(database).Collection(collection).Drop(ctx); err != nil {
		return nil, mongoErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropDatabase(rc *plugin.RequestContext) (any, error) {
	database, err := safeName(rc.Param("database"), "database")
	if err != nil {
		return nil, err
	}
	if isInternalDatabase(database) {
		return nil, fmt.Errorf("%w: %s is a system database and cannot be dropped here", plugin.ErrForbidden, database)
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
	// MongoDB answers ok to dropping a name it doesn't have; refuse instead,
	// so a mistyped or case-varied name is never reported as a drop.
	found, err := s.client.ListDatabaseNames(ctx, bson.D{{Key: "name", Value: database}})
	if err != nil {
		return nil, mongoErr(err)
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("%w: database %s does not exist", plugin.ErrNotFound, database)
	}
	if err := s.client.Database(database).Drop(ctx); err != nil {
		return nil, mongoErr(err)
	}
	return actionResult{OK: true}, nil
}
