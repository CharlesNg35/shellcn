package mongodb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func commandStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := mongoSession(rc)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(client)
	enc := json.NewEncoder(client)
	for {
		var req sqldb.QueryRequest
		if err := dec.Decode(&req); err != nil {
			if client.Context().Err() != nil || errors.Is(err, io.EOF) {
				return nil
			}
			if err := enc.Encode(map[string]any{"error": "Invalid MongoDB command request."}); err != nil {
				return err
			}
			continue
		}
		database := stringDefault(rc.Param("database"), s.opts.Database)
		result, err := executeCommandRequest(client.Context(), s, database, req)
		rc.Audit(commandAuditResult(err), commandAuditParams(req.Query, result, err), err)
		if err != nil {
			payload := map[string]any{"error": err.Error()}
			var confirmErr confirmationError
			if errors.As(err, &confirmErr) {
				payload["requiresConfirmation"] = true
				payload["confirmMessage"] = "This MongoDB command can change data, schema, or server state. Review it before running."
			}
			if err := enc.Encode(payload); err != nil {
				return err
			}
			continue
		}
		if err := enc.Encode(result); err != nil {
			return err
		}
	}
}

func completionRoute(*plugin.RequestContext) (any, error) {
	commands := []string{
		`{"find": "collection", "filter": {}, "limit": 50}`,
		`{"aggregate": "collection", "pipeline": []}`,
		`{"count": "collection", "query": {}}`,
		`{"distinct": "collection", "key": "field", "query": {}}`,
		`{"listCollections": 1}`,
		`{"dbStats": 1}`,
		`{"serverStatus": 1}`,
		`{"currentOp": 1, "$all": true}`,
		`{"buildInfo": 1}`,
	}
	items := make([]sqldb.CompletionItem, 0, len(commands))
	for _, command := range commands {
		items = append(items, sqldb.CompletionItem{Label: command, Type: "keyword", Apply: command})
	}
	return items, nil
}

func executeCommandRequest(parent context.Context, s *Session, database string, req sqldb.QueryRequest) (sqldb.QueryResult, error) {
	command, err := parseExtJSON(req.Query)
	if err != nil {
		return sqldb.QueryResult{}, err
	}
	name := commandName(command)
	if name == "" {
		return sqldb.QueryResult{}, fmt.Errorf("%w: command document is empty", plugin.ErrInvalidInput)
	}
	if s.opts.ReadOnly && !isReadOnlyCommand(name, command) {
		return sqldb.QueryResult{}, fmt.Errorf("%w: read-only mode blocks write commands", plugin.ErrForbidden)
	}
	if s.opts.RequireConfirm && !req.Confirm && !isReadOnlyCommand(name, command) {
		return sqldb.QueryResult{}, confirmationError{message: "command requires confirmation"}
	}
	ctx, cancel := commandContext(parent, s)
	defer cancel()
	start := time.Now()
	var out bson.M
	if err := s.client.Database(database).RunCommand(ctx, orderedCommand(command)).Decode(&out); err != nil {
		return sqldb.QueryResult{}, mongoErr(err)
	}
	columns, rows := commandRows(out)
	return sqldb.QueryResult{
		Columns:    columns,
		Rows:       rows,
		RowCount:   int64(len(rows)),
		ElapsedMS:  time.Since(start).Milliseconds(),
		Statement:  req.Query,
		CommandTag: name,
	}, nil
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

func orderedCommand(in bson.M) bson.D {
	keys := make([]string, 0, len(in))
	for key := range in {
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return bson.D{}
	}
	first := keys[0]
	for _, candidate := range []string{"find", "aggregate", "count", "distinct", "listCollections", "listIndexes", "dbStats", "collStats", "serverStatus", "currentOp", "buildInfo", "ping"} {
		if _, ok := in[candidate]; ok {
			first = candidate
			break
		}
	}
	out := bson.D{{Key: first, Value: in[first]}}
	sort.Strings(keys)
	for _, key := range keys {
		if key != first {
			out = append(out, bson.E{Key: key, Value: in[key]})
		}
	}
	return out
}

func commandName(command bson.M) string {
	for _, key := range []string{"find", "aggregate", "count", "distinct", "listCollections", "listIndexes", "dbStats", "collStats", "serverStatus", "currentOp", "buildInfo", "ping", "insert", "update", "delete", "drop", "dropDatabase", "create"} {
		if _, ok := command[key]; ok {
			return key
		}
	}
	for key := range command {
		return key
	}
	return ""
}

func isReadOnlyCommand(name string, command bson.M) bool {
	switch name {
	case "find", "count", "distinct", "listCollections", "listIndexes", "dbStats", "collStats", "serverStatus", "currentOp", "buildInfo", "ping":
		return true
	case "aggregate":
		return !pipelineWrites(command["pipeline"])
	default:
		return false
	}
}

func pipelineWrites(value any) bool {
	pipeline, ok := value.(bson.A)
	if !ok {
		return false
	}
	for _, stage := range pipeline {
		doc, ok := stage.(bson.M)
		if !ok {
			continue
		}
		if _, ok := doc["$out"]; ok {
			return true
		}
		if _, ok := doc["$merge"]; ok {
			return true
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

func commandAuditParams(command string, result sqldb.QueryResult, err error) map[string]string {
	params := map[string]string{"command": commandNameForAudit(command), "hash": sqldb.QueryHash(command)}
	if result.ElapsedMS > 0 {
		params["elapsedMs"] = strconv.FormatInt(result.ElapsedMS, 10)
	}
	if err != nil {
		params["error"] = err.Error()
	}
	return params
}

func commandNameForAudit(raw string) string {
	doc, err := parseExtJSON(raw)
	if err != nil {
		return ""
	}
	return commandName(doc)
}

func commandContext(parent context.Context, s *Session) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, s.opts.Timeout)
}
