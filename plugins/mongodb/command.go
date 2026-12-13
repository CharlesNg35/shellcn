package mongodb

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// cursorHasMore reports a cursor the server kept open: only the first batch
// was returned and the rest needs getMore.
func cursorHasMore(doc bson.M) bool {
	cursor, ok := doc["cursor"].(bson.D)
	if !ok {
		return false
	}
	switch id := lookup(cursor, "id").(type) {
	case int64:
		return id != 0
	case int32:
		return id != 0
	}
	return false
}

func commandRows(doc bson.M) ([]string, [][]any) {
	plain := bsonMap(doc)
	if cursor, ok := plain["cursor"].(map[string]any); ok {
		if batch, ok := cursor["firstBatch"].([]any); ok {
			return docsRows(batch)
		}
	}
	if cursor, ok := doc["cursor"].(bson.M); ok {
		if batch, ok := cursor["firstBatch"].(bson.A); ok {
			return docsRows(batch)
		}
	}
	return docRows(doc)
}

func docsRows(values []any) ([]string, [][]any) {
	columns := []string{}
	seen := map[string]bool{}
	rows := make([][]any, 0, len(values))
	mapped := make([]map[string]any, 0, len(values))
	for _, value := range values {
		plain, _ := value.(map[string]any)
		if doc, ok := value.(bson.M); ok {
			plain = bsonMap(doc)
		}
		if plain == nil {
			plain = map[string]any{"value": value}
		}
		mapped = append(mapped, plain)
		for key := range plain {
			if !seen[key] {
				seen[key] = true
				columns = append(columns, key)
			}
		}
	}
	sort.Strings(columns)
	for _, doc := range mapped {
		row := make([]any, 0, len(columns))
		for _, key := range columns {
			row = append(row, displayValue(key, doc[key]))
		}
		rows = append(rows, row)
	}
	return columns, rows
}

func docRows(doc bson.M) ([]string, [][]any) {
	plain := bsonMap(doc)
	keys := make([]string, 0, len(plain))
	for key := range plain {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([][]any, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, []any{key, displayValue(key, plain[key])})
	}
	return []string{"key", "value"}, rows
}

// commandName is the command document's first key: MongoDB dispatches on it,
// and keeping the author's order makes it deterministic.
func commandName(command bson.D) string {
	if len(command) == 0 {
		return ""
	}
	return command[0].Key
}

var readOnlyCommands = map[string]bool{
	"find": true, "count": true, "distinct": true, "listCollections": true, "listIndexes": true,
	"listDatabases": true, "dbStats": true, "collStats": true, "serverStatus": true,
	"currentOp": true, "buildInfo": true, "ping": true, "hello": true, "isMaster": true,
	"connectionStatus": true, "hostInfo": true,
}

func isReadOnlyCommand(command bson.D) bool {
	name := commandName(command)
	if name == "aggregate" {
		return !pipelineWrites(lookup(command, "pipeline"))
	}
	return readOnlyCommands[name]
}

// serverJSOperators run JavaScript on the server. They cannot write, but they
// can burn the server's CPU, so a read-only connection refuses them.
var serverJSOperators = map[string]bool{"$where": true, "$function": true, "$accumulator": true}

// runsServerJS reports a server-side JavaScript operator anywhere in value.
// Input nesting is capped before it gets here, so the recursion is bounded.
func runsServerJS(value any) bool {
	switch v := value.(type) {
	case bson.D:
		for _, e := range v {
			if serverJSOperators[e.Key] || runsServerJS(e.Value) {
				return true
			}
		}
	case bson.M:
		for k, inner := range v {
			if serverJSOperators[k] || runsServerJS(inner) {
				return true
			}
		}
	case bson.A:
		for _, inner := range v {
			if runsServerJS(inner) {
				return true
			}
		}
	}
	return false
}

// errServerJS is what every read-only path answers for server-side JavaScript.
var errServerJS = fmt.Errorf("%w: read-only mode blocks server-side JavaScript ($where, $function, $accumulator)", plugin.ErrForbidden)

// readOnlyQuery is the gate every user-written filter, pipeline or command
// passes on a read-only connection before it reaches the server.
func readOnlyQuery(s *Session, value any) error {
	if s.opts.ReadOnly && runsServerJS(value) {
		return errServerJS
	}
	return nil
}

func lookup(doc bson.D, key string) any {
	for _, e := range doc {
		if e.Key == key {
			return e.Value
		}
	}
	return nil
}

// pipelineWrites reports a $out or $merge stage. Decoded stages are bson.D,
// so both document shapes are checked.
func pipelineWrites(value any) bool {
	pipeline, ok := value.(bson.A)
	if !ok {
		return false
	}
	for _, stage := range pipeline {
		var keys []string
		switch doc := stage.(type) {
		case bson.D:
			for _, e := range doc {
				keys = append(keys, e.Key)
			}
		case bson.M:
			for k := range doc {
				keys = append(keys, k)
			}
		}
		for _, k := range keys {
			if k == "$out" || k == "$merge" {
				return true
			}
		}
	}
	return false
}

func commandAuditResult(err error) plugin.AuditResult {
	if err == nil {
		return plugin.AuditAllowed
	}
	var confirmErr confirmationError
	if errors.As(err, &confirmErr) || errors.Is(err, plugin.ErrForbidden) {
		return plugin.AuditDenied
	}
	return plugin.AuditError
}

func commandContext(parent context.Context, s *Session) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, s.opts.Timeout)
}
