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
			payload := map[string]any{"error": err.Error(), "requestId": req.RequestID}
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
	command, err := parseDocument(req.Query)
	if err != nil {
		return sqldb.QueryResult{}, err
	}
	name := commandName(command)
	if name == "" {
		return sqldb.QueryResult{}, fmt.Errorf("%w: command document is empty", plugin.ErrInvalidInput)
	}
	if s.opts.ReadOnly && !isReadOnlyCommand(command) {
		return sqldb.QueryResult{}, fmt.Errorf("%w: read-only mode blocks write commands", plugin.ErrForbidden)
	}
	if s.opts.RequireConfirm && !req.Confirm && !isReadOnlyCommand(command) {
		return sqldb.QueryResult{}, confirmationError{message: "command requires confirmation"}
	}
	ctx, cancel := commandContext(parent, s)
	defer cancel()
	start := time.Now()
	var out bson.M
	if err := s.client.Database(database).RunCommand(ctx, command).Decode(&out); err != nil {
		return sqldb.QueryResult{}, mongoErr(err)
	}
	columns, rows := commandRows(out)
	result := sqldb.QueryResult{
		RequestID:  req.RequestID,
		Columns:    columns,
		Rows:       rows,
		RowCount:   int64(len(rows)),
		ElapsedMS:  time.Since(start).Milliseconds(),
		Statement:  req.Query,
		CommandTag: name,
	}
	if cursorHasMore(out) {
		result.Truncated = true
		result.RowLimit = len(rows)
	}
	return result, nil
}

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
	doc, err := parseDocument(raw)
	if err != nil {
		return ""
	}
	return commandName(doc)
}

func commandContext(parent context.Context, s *Session) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, s.opts.Timeout)
}
