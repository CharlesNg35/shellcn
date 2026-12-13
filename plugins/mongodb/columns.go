package mongodb

import (
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// columnSampleSize is how many documents the grid's column set is inferred
// from: enough to see the fields of a heterogeneous collection, small enough to
// stay an index-free bounded read.
const columnSampleSize = 200

// documentColumns infers the documents grid's columns from a sample: the union
// of top-level fields in first-seen order, _id first, each typed by its first
// non-null value so numbers align and dates format.
func documentColumns(rc *plugin.RequestContext) (any, error) {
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
	cur, err := s.client.Database(database).Collection(collection).Find(ctx, bson.D{}, options.Find().SetLimit(columnSampleSize))
	if err != nil {
		return nil, mongoErr(err)
	}
	var docs []bson.D
	if err := cur.All(ctx, &docs); err != nil {
		return nil, mongoErr(err)
	}
	return plugin.Page[plugin.TableRow]{Items: inferColumns(docs)}, nil
}

func inferColumns(docs []bson.D) []plugin.TableRow {
	order := []string{"_id"}
	types := map[string]plugin.ColumnType{"_id": plugin.ColumnText}
	// A field whose documents disagree on its type stays untyped, so mixed
	// values are neither right-aligned as numbers nor formatted as dates.
	mixed := map[string]bool{}
	for _, doc := range docs {
		for _, e := range doc {
			t, seen := types[e.Key]
			next := bsonColumnType(e.Value)
			switch {
			case !seen:
				order = append(order, e.Key)
				types[e.Key] = next
			case next == "" || e.Key == "_id":
			case t == "":
				types[e.Key] = next
			case t != next:
				mixed[e.Key] = true
			}
		}
	}
	out := make([]plugin.TableRow, 0, len(order))
	for _, key := range order {
		t := types[key]
		if mixed[key] {
			t = ""
		}
		out = append(out, plugin.TableRow{
			"name": key, "columnType": t, "sortable": true, "filterable": true,
		})
	}
	return out
}

func bsonColumnType(v any) plugin.ColumnType {
	switch v.(type) {
	case nil:
		return ""
	case int32, int64, float64, bson.Decimal128:
		return plugin.ColumnNumber
	case bson.DateTime:
		return plugin.ColumnDateTime
	case bool:
		return plugin.ColumnBool
	case bson.D, bson.A, bson.M:
		return plugin.ColumnJSON
	default:
		return plugin.ColumnText
	}
}
