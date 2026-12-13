package mongodb

import (
	"fmt"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// defaultFindLimit caps a find written without .limit(), like the shell's
// first page of results.
const defaultFindLimit = 50

// shellCommand is one console statement as the command document it runs.
type shellCommand struct {
	command bson.D
	// admin runs the command against the admin database (listDatabases).
	admin bool
	// values names the result field whose array is shown as rows.
	values string
}

// translateShell turns one mongosh-style statement into a command. Input
// starting with "{" is a raw Extended JSON command document.
func translateShell(statement string) (shellCommand, error) {
	if strings.HasPrefix(strings.TrimSpace(statement), "{") {
		doc, err := parseDocument(statement)
		if err != nil {
			return shellCommand{}, err
		}
		return shellCommand{command: doc}, nil
	}
	p := &shellParser{src: statement}
	cmd, err := p.statement()
	if err != nil {
		return shellCommand{}, err
	}
	p.accept(';')
	if !p.eof() {
		return shellCommand{}, p.fail(p.pos, len(statement)-p.pos, "unexpected text after the statement")
	}
	cmd.command = plainNumbers(cmd.command).(bson.D)
	return cmd, nil
}

func (p *shellParser) statement() (shellCommand, error) {
	start := p.pos
	switch head := p.ident(); head {
	case "show":
		return p.show()
	case "db":
	case "":
		return shellCommand{}, p.fail(p.peekPos(), 1, "expected a statement such as db.collection.find({}) or show collections")
	default:
		return shellCommand{}, p.fail(start, len(head), "expected db or show, not %s", head)
	}
	collection, at, err := p.collection()
	if err != nil {
		return shellCommand{}, err
	}
	if collection == "" {
		return p.dbMethod(at)
	}
	return p.collectionCall(collection)
}

func (p *shellParser) peekPos() int {
	p.skipSpace()
	return p.pos
}

func (p *shellParser) show() (shellCommand, error) {
	at := p.peekPos()
	switch what := p.ident(); what {
	case "dbs", "databases":
		return shellCommand{command: bson.D{{Key: "listDatabases", Value: int32(1)}}, admin: true, values: "databases"}, nil
	case "collections", "tables":
		return shellCommand{command: bson.D{{Key: "listCollections", Value: int32(1)}, {Key: "nameOnly", Value: true}}}, nil
	default:
		return shellCommand{}, p.fail(at, max(len(what), 1), "show supports dbs and collections")
	}
}

var dbMethods = map[string]bool{
	"runCommand": true, "adminCommand": true, "getCollectionNames": true, "getCollectionInfos": true, "stats": true, "getCollection": true,
}

// collection reads what follows db: a collection name (db.users, db.a.b,
// db["users"], db.getCollection("users")), or "" with the position of a
// database method name.
func (p *shellParser) collection() (string, int, error) {
	if p.accept('[') {
		at := p.peekPos()
		name, err := p.str()
		if err != nil || name == "" {
			return "", 0, p.fail(at, 1, "expected a collection name in quotes")
		}
		if err := p.expect(']', "']'"); err != nil {
			return "", 0, err
		}
		return name, at, nil
	}
	if err := p.expect('.', "'.' after db"); err != nil {
		return "", 0, err
	}
	at := p.peekPos()
	first := p.ident()
	if first == "" {
		return "", 0, p.fail(at, 1, "expected a collection or database method name")
	}
	if dbMethods[first] && p.peek() == '(' {
		if first != "getCollection" {
			p.pos = at
			return "", at, nil
		}
		args, _, err := p.args()
		if err != nil {
			return "", 0, err
		}
		name, ok := oneString(args)
		if !ok || name == "" {
			return "", 0, p.fail(at, p.pos-at, "getCollection takes a collection name")
		}
		return name, at, nil
	}
	name := first
	for p.peek() == '.' {
		save := p.pos
		p.pos++
		part := p.ident()
		if part == "" {
			return "", 0, p.fail(p.pos, 1, "expected a name after '.'")
		}
		if p.peek() == '(' {
			p.pos = save
			break
		}
		name += "." + part
	}
	return name, at, nil
}

func oneString(args []any) (string, bool) {
	if len(args) != 1 {
		return "", false
	}
	s, ok := args[0].(string)
	return s, ok
}

func (p *shellParser) dbMethod(at int) (shellCommand, error) {
	name := p.ident()
	args, argAt, err := p.args()
	if err != nil {
		return shellCommand{}, err
	}
	switch name {
	case "runCommand", "adminCommand":
		if len(args) != 1 {
			return shellCommand{}, p.fail(at, p.pos-at, "%s takes one command document", name)
		}
		doc, ok := args[0].(bson.D)
		if !ok || len(doc) == 0 {
			if s, isString := args[0].(string); isString && s != "" {
				doc = bson.D{{Key: s, Value: int32(1)}}
			} else {
				return shellCommand{}, p.fail(argAt[0], 1, "%s takes a command document such as { ping: 1 }", name)
			}
		}
		return shellCommand{command: doc, admin: name == "adminCommand"}, nil
	case "getCollectionNames":
		return shellCommand{command: bson.D{{Key: "listCollections", Value: int32(1)}, {Key: "nameOnly", Value: true}}}, nil
	case "getCollectionInfos":
		cmd := bson.D{{Key: "listCollections", Value: int32(1)}}
		if len(args) > 0 {
			filter, err := p.docArg(args, argAt, 0, "filter")
			if err != nil {
				return shellCommand{}, err
			}
			cmd = append(cmd, bson.E{Key: "filter", Value: filter})
		}
		return shellCommand{command: cmd}, nil
	case "stats":
		return shellCommand{command: bson.D{{Key: "dbStats", Value: int32(1)}}}, nil
	}
	return shellCommand{}, p.fail(at, len(name), "db.%s() is not supported", name)
}

func (p *shellParser) docArg(args []any, at []int, i int, what string) (bson.D, error) {
	if i >= len(args) {
		return bson.D{}, nil
	}
	doc, ok := args[i].(bson.D)
	if !ok {
		return nil, p.fail(at[i], 1, "the %s must be a document", what)
	}
	return doc, nil
}

func (p *shellParser) methodName() (string, int, error) {
	if err := p.expect('.', "'.' and a method"); err != nil {
		return "", 0, err
	}
	at := p.peekPos()
	name := p.ident()
	if name == "" {
		return "", 0, p.fail(at, 1, "expected a method name")
	}
	return name, at, nil
}

func (p *shellParser) collectionCall(coll string) (shellCommand, error) {
	method, at, err := p.methodName()
	if err != nil {
		return shellCommand{}, err
	}
	args, argAt, err := p.args()
	if err != nil {
		return shellCommand{}, err
	}
	arity := func(maxArgs int) error {
		if len(args) > maxArgs {
			return p.fail(argAt[maxArgs], 1, "%s takes at most %d arguments", method, maxArgs)
		}
		return nil
	}
	doc := func(i int, what string) (bson.D, error) { return p.docArg(args, argAt, i, what) }
	// options reads an options document that must not restate what the
	// method's own arguments already set; the server would only answer with a
	// cryptic duplicate-field error.
	options := func(i int, reserved ...string) (bson.D, error) {
		opts, err := doc(i, "options")
		if err != nil {
			return nil, err
		}
		for _, e := range opts {
			if slices.Contains(reserved, e.Key) {
				return nil, p.fail(argAt[i], 1, "%s options cannot set %q: it comes from the method's arguments", method, e.Key)
			}
		}
		return opts, nil
	}
	required := func(i int, what string) (bson.D, error) {
		if i >= len(args) {
			return nil, p.fail(at, len(method), "%s needs a %s", method, what)
		}
		return doc(i, what)
	}
	switch method {
	case "find", "findOne":
		if err := arity(2); err != nil {
			return shellCommand{}, err
		}
		filter, err := doc(0, "filter")
		if err != nil {
			return shellCommand{}, err
		}
		cmd := bson.D{{Key: "find", Value: coll}, {Key: "filter", Value: filter}}
		if len(args) > 1 {
			projection, err := doc(1, "projection")
			if err != nil {
				return shellCommand{}, err
			}
			cmd = append(cmd, bson.E{Key: "projection", Value: projection})
		}
		if method == "findOne" {
			cmd = append(cmd, bson.E{Key: "limit", Value: int32(1)}, bson.E{Key: "singleBatch", Value: true})
			return shellCommand{command: cmd}, p.noChain()
		}
		return p.findChain(cmd)
	case "aggregate":
		if err := arity(2); err != nil {
			return shellCommand{}, err
		}
		pipeline := bson.A{}
		if len(args) > 0 {
			list, ok := args[0].(bson.A)
			if !ok {
				return shellCommand{}, p.fail(argAt[0], 1, "aggregate takes a pipeline array")
			}
			pipeline = list
		}
		cmd := bson.D{{Key: "aggregate", Value: coll}, {Key: "pipeline", Value: pipeline}}
		opts, err := options(1, "aggregate", "pipeline")
		if err != nil {
			return shellCommand{}, err
		}
		hasCursor := false
		for _, e := range opts {
			hasCursor = hasCursor || e.Key == "cursor"
			cmd = append(cmd, e)
		}
		if !hasCursor {
			cmd = append(cmd, bson.E{Key: "cursor", Value: bson.D{}})
		}
		return shellCommand{command: cmd}, p.noChain("toArray", "pretty")
	case "countDocuments", "count":
		if err := arity(1); err != nil {
			return shellCommand{}, err
		}
		filter, err := doc(0, "filter")
		if err != nil {
			return shellCommand{}, err
		}
		return shellCommand{command: bson.D{{Key: "count", Value: coll}, {Key: "query", Value: filter}}}, p.noChain()
	case "estimatedDocumentCount":
		return shellCommand{command: bson.D{{Key: "count", Value: coll}}}, p.noChain()
	case "distinct":
		if err := arity(2); err != nil {
			return shellCommand{}, err
		}
		key, ok := oneString(args[:min(1, len(args))])
		if !ok {
			return shellCommand{}, p.fail(at, len(method), "distinct needs a field name")
		}
		filter, err := doc(1, "filter")
		if err != nil {
			return shellCommand{}, err
		}
		return shellCommand{command: bson.D{{Key: "distinct", Value: coll}, {Key: "key", Value: key}, {Key: "query", Value: filter}}, values: "values"}, p.noChain()
	case "insertOne":
		d, err := required(0, "document")
		if err != nil {
			return shellCommand{}, err
		}
		return shellCommand{command: bson.D{{Key: "insert", Value: coll}, {Key: "documents", Value: bson.A{d}}}}, p.noChain()
	case "insertMany":
		if len(args) == 0 {
			return shellCommand{}, p.fail(at, len(method), "insertMany needs an array of documents")
		}
		list, ok := args[0].(bson.A)
		if !ok || len(list) == 0 {
			return shellCommand{}, p.fail(argAt[0], 1, "insertMany takes a non-empty array of documents")
		}
		for _, item := range list {
			if _, ok := item.(bson.D); !ok {
				return shellCommand{}, p.fail(argAt[0], 1, "insertMany takes documents only")
			}
		}
		return shellCommand{command: bson.D{{Key: "insert", Value: coll}, {Key: "documents", Value: list}}}, p.noChain()
	case "updateOne", "updateMany", "replaceOne":
		if err := arity(3); err != nil {
			return shellCommand{}, err
		}
		filter, err := required(0, "filter")
		if err != nil {
			return shellCommand{}, err
		}
		if len(args) < 2 {
			return shellCommand{}, p.fail(at, len(method), "%s needs a filter and an update", method)
		}
		var update any
		switch u := args[1].(type) {
		case bson.D:
			update = u
		case bson.A:
			if method == "replaceOne" {
				return shellCommand{}, p.fail(argAt[1], 1, "replaceOne takes a replacement document")
			}
			update = u
		default:
			return shellCommand{}, p.fail(argAt[1], 1, "the update must be a document or a pipeline")
		}
		opts, err := options(2, "q", "u", "multi")
		if err != nil {
			return shellCommand{}, err
		}
		stmt := bson.D{{Key: "q", Value: filter}, {Key: "u", Value: update}, {Key: "multi", Value: method == "updateMany"}}
		stmt = append(stmt, opts...)
		return shellCommand{command: bson.D{{Key: "update", Value: coll}, {Key: "updates", Value: bson.A{stmt}}}}, p.noChain()
	case "deleteOne", "deleteMany":
		if err := arity(2); err != nil {
			return shellCommand{}, err
		}
		filter, err := required(0, "filter")
		if err != nil {
			return shellCommand{}, err
		}
		limit := int32(0)
		if method == "deleteOne" {
			limit = 1
		}
		opts, err := options(1, "q", "limit")
		if err != nil {
			return shellCommand{}, err
		}
		stmt := append(bson.D{{Key: "q", Value: filter}, {Key: "limit", Value: limit}}, opts...)
		return shellCommand{command: bson.D{{Key: "delete", Value: coll}, {Key: "deletes", Value: bson.A{stmt}}}}, p.noChain()
	case "createIndex":
		if err := arity(2); err != nil {
			return shellCommand{}, err
		}
		keys, err := required(0, "key document")
		if err != nil {
			return shellCommand{}, err
		}
		opts, err := options(1, "key")
		if err != nil {
			return shellCommand{}, err
		}
		index := bson.D{{Key: "key", Value: keys}}
		named := false
		for _, e := range opts {
			named = named || e.Key == "name"
			index = append(index, e)
		}
		if !named {
			index = append(index, bson.E{Key: "name", Value: indexName(keys)})
		}
		return shellCommand{command: bson.D{{Key: "createIndexes", Value: coll}, {Key: "indexes", Value: bson.A{index}}}}, p.noChain()
	case "dropIndex":
		if len(args) != 1 {
			return shellCommand{}, p.fail(at, len(method), "dropIndex takes an index name or key document")
		}
		return shellCommand{command: bson.D{{Key: "dropIndexes", Value: coll}, {Key: "index", Value: args[0]}}}, p.noChain()
	case "getIndexes":
		return shellCommand{command: bson.D{{Key: "listIndexes", Value: coll}}}, p.noChain()
	case "stats":
		return shellCommand{command: bson.D{{Key: "collStats", Value: coll}}}, p.noChain()
	case "drop":
		return shellCommand{command: bson.D{{Key: "drop", Value: coll}}}, p.noChain()
	}
	return shellCommand{}, p.fail(at, len(method), "%s() is not supported on a collection", method)
}

// findChain reads the cursor modifiers chained after find().
func (p *shellParser) findChain(cmd bson.D) (shellCommand, error) {
	limited := false
	for p.peek() == '.' {
		method, at, err := p.methodName()
		if err != nil {
			return shellCommand{}, err
		}
		args, argAt, err := p.args()
		if err != nil {
			return shellCommand{}, err
		}
		key := ""
		switch method {
		case "sort", "projection", "hint", "collation", "max", "min":
			key = method
		case "limit", "skip", "batchSize", "maxTimeMS":
			key = method
		case "comment":
			key = "comment"
		case "toArray", "pretty":
			if len(args) > 0 {
				return shellCommand{}, p.fail(at, len(method), "%s takes no arguments", method)
			}
			continue
		default:
			return shellCommand{}, p.fail(at, len(method), ".%s() is not supported after find", method)
		}
		if len(args) != 1 {
			return shellCommand{}, p.fail(at, len(method), ".%s() takes one argument", method)
		}
		value := args[0]
		switch key {
		case "limit", "skip", "batchSize", "maxTimeMS":
			n, ok := wholeNumber(value)
			if !ok || n < 0 {
				return shellCommand{}, p.fail(argAt[0], 1, ".%s() takes a non-negative integer", method)
			}
			value = n
			if key == "limit" {
				limited = true
				if n == 0 {
					continue
				}
			}
		case "sort", "projection", "collation", "max", "min":
			if _, ok := value.(bson.D); !ok {
				return shellCommand{}, p.fail(argAt[0], 1, ".%s() takes a document", method)
			}
		}
		cmd = setKey(cmd, key, value)
	}
	if !limited {
		cmd = append(cmd, bson.E{Key: "limit", Value: int32(defaultFindLimit)})
	}
	return shellCommand{command: cmd}, nil
}

// noChain accepts only the given result helpers after a call that does not
// return a cursor the console can modify.
func (p *shellParser) noChain(allowed ...string) error {
	for p.peek() == '.' {
		method, at, err := p.methodName()
		if err != nil {
			return err
		}
		ok := false
		for _, a := range allowed {
			ok = ok || a == method
		}
		if !ok {
			return p.fail(at, len(method), ".%s() is not supported here", method)
		}
		if _, _, err := p.args(); err != nil {
			return err
		}
	}
	return nil
}

func wholeNumber(v any) (int64, bool) {
	switch n := v.(type) {
	case shellInt:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		if n == float64(int64(n)) {
			return int64(n), true
		}
	}
	return 0, false
}

func setKey(doc bson.D, key string, value any) bson.D {
	for i := range doc {
		if doc[i].Key == key {
			doc[i].Value = value
			return doc
		}
	}
	return append(doc, bson.E{Key: key, Value: value})
}

// indexName is the server's default name for an index: field_direction pairs.
func indexName(keys bson.D) string {
	parts := make([]string, 0, len(keys))
	for _, e := range keys {
		parts = append(parts, fmt.Sprintf("%s_%v", e.Key, e.Value))
	}
	return strings.Join(parts, "_")
}
