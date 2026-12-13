package mongodb

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const confirmMessage = "This MongoDB command can change data, schema, or server state. Review it before running."

// consoleError is a failed console request: which statement failed, the
// statements that completed before it and where the input went wrong.
type consoleError struct {
	err       error
	index     int
	span      sqldb.StatementSpan
	completed []sqldb.StatementResult
}

func (e *consoleError) Error() string { return e.err.Error() }
func (e *consoleError) Unwrap() error { return e.err }

func commandStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := mongoSession(rc)
	if err != nil {
		return err
	}
	database, err := consoleDatabase(rc, s)
	if err != nil {
		return err
	}
	var names []string
	return plugin.QueryStream[sqldb.QueryRequest]{
		Policy: plugin.QueryPolicy{ConfirmMessage: confirmMessage},
		Run: func(ctx context.Context, req sqldb.QueryRequest) (any, error) {
			var result sqldb.QueryResult
			var err error
			result, names, err = runConsole(ctx, s, database, req)
			return result, err
		},
		AuditParams: func(req sqldb.QueryRequest, result any, err error) map[string]string {
			r, _ := result.(sqldb.QueryResult)
			return commandAuditParams(names, req.Query, r, err)
		},
		ErrorFields: errorFields,
		Info:        sqldb.QueryStreamInfo{Info: sqldb.StreamInfo{ReadOnly: s.opts.ReadOnly}},
	}.Serve(rc, client)
}

// consoleDatabase is the database the console runs in: the stream's
// database param, else the connection's default.
func consoleDatabase(rc *plugin.RequestContext, s *Session) (string, error) {
	database := strings.TrimSpace(rc.Param("database"))
	if database == "" {
		database = queryParam(rc, "database")
	}
	if database == "" {
		return s.opts.Database, nil
	}
	return safeName(database, "database")
}

// errorFields says where a failed console request went wrong.
func errorFields(req sqldb.QueryRequest, err error) map[string]any {
	var ce *consoleError
	if !errors.As(err, &ce) {
		return nil
	}
	fields := map[string]any{"statementIndex": ce.index}
	if len(ce.completed) > 0 {
		fields["statements"] = ce.completed
	}
	if ce.span.End > ce.span.Start {
		fields["statementRange"] = unitRange(req.Query, ce.span.Start, ce.span.End)
	}
	var se *shellError
	if errors.As(err, &se) {
		from := ce.span.Start + se.offset
		fields["errorRange"] = unitRange(req.Query, from, from+se.length)
	}
	return fields
}

// executeCommandRequest runs console input: one or more shell statements or
// a raw command document. Every statement is translated and checked against
// read-only mode and confirmation before any of them runs.
func executeCommandRequest(parent context.Context, s *Session, database string, req sqldb.QueryRequest) (sqldb.QueryResult, error) {
	result, _, err := runConsole(parent, s, database, req)
	return result, err
}

func runConsole(parent context.Context, s *Session, database string, req sqldb.QueryRequest) (sqldb.QueryResult, []string, error) {
	spans := splitShell(req.Query)
	if len(spans) == 0 {
		return sqldb.QueryResult{}, nil, fmt.Errorf("%w: command is empty", plugin.ErrInvalidInput)
	}
	if strings.HasPrefix(strings.TrimSpace(req.Query), "{") {
		trimmed := strings.TrimSpace(req.Query)
		lead := strings.Index(req.Query, trimmed)
		spans = []sqldb.StatementSpan{{Text: trimmed, Start: lead, End: lead + len(trimmed)}}
	}
	if req.Cursor != nil && len(spans) > 1 {
		i := sqldb.StatementAt(req.Query, spans, byteOffset(req.Query, *req.Cursor))
		spans = spans[i : i+1]
	}
	commands := make([]shellCommand, len(spans))
	names := make([]string, len(spans))
	for i, sp := range spans {
		cmd, err := translateShell(sp.Text)
		if err != nil {
			return sqldb.QueryResult{}, names[:i], &consoleError{err: err, index: i, span: sp}
		}
		name := commandName(cmd.command)
		if name == "" {
			return sqldb.QueryResult{}, names[:i], &consoleError{err: fmt.Errorf("%w: command document is empty", plugin.ErrInvalidInput), index: i, span: sp}
		}
		commands[i] = cmd
		names[i] = name
	}
	for i, cmd := range commands {
		if err := refuseSystemDrop(database, cmd); err != nil {
			return sqldb.QueryResult{}, names, &consoleError{err: err, index: i, span: spans[i]}
		}
		if err := readOnlyQuery(s, cmd.command); err != nil {
			return sqldb.QueryResult{}, names, &consoleError{err: err, index: i, span: spans[i]}
		}
		if isReadOnlyCommand(cmd.command) {
			continue
		}
		if s.opts.ReadOnly {
			return sqldb.QueryResult{}, names, &consoleError{err: fmt.Errorf("%w: read-only mode blocks write commands", plugin.ErrForbidden), index: i, span: spans[i]}
		}
		if s.opts.RequireConfirm && !req.Confirm {
			return sqldb.QueryResult{}, names, &consoleError{err: confirmationError{message: "command requires confirmation"}, index: i, span: spans[i]}
		}
	}
	results := make([]sqldb.StatementResult, 0, len(commands))
	for i, cmd := range commands {
		res, err := runShellCommand(parent, s, database, cmd, spans[i].Text)
		if err != nil {
			return sqldb.QueryResult{RequestID: req.RequestID}, names, &consoleError{err: err, index: i, span: spans[i], completed: results}
		}
		res.Range = unitRange(req.Query, spans[i].Start, spans[i].End)
		results = append(results, res)
	}
	last := results[len(results)-1]
	return sqldb.QueryResult{
		RequestID:   req.RequestID,
		Columns:     last.Columns,
		ColumnTypes: last.ColumnTypes,
		Rows:        last.Rows,
		RowCount:    last.RowCount,
		ElapsedMS:   last.ElapsedMS,
		Statement:   last.Statement,
		CommandTag:  last.CommandTag,
		Truncated:   last.Truncated,
		RowLimit:    last.RowLimit,
		Statements:  results,
	}, names, nil
}

// refuseSystemDrop keeps the console from dropping admin, config or local,
// which the drop-database action refuses too.
func refuseSystemDrop(database string, cmd shellCommand) error {
	if cmd.admin {
		database = "admin"
	}
	if strings.EqualFold(commandName(cmd.command), "dropDatabase") && isInternalDatabase(database) {
		return fmt.Errorf("%w: %s is a system database and cannot be dropped", plugin.ErrForbidden, database)
	}
	return nil
}

func runShellCommand(parent context.Context, s *Session, database string, cmd shellCommand, text string) (sqldb.StatementResult, error) {
	if cmd.admin {
		database = "admin"
	}
	ctx, cancel := commandContext(parent, s)
	defer cancel()
	start := time.Now()
	var out bson.M
	if err := s.client.Database(database).RunCommand(ctx, cmd.command).Decode(&out); err != nil {
		return sqldb.StatementResult{}, mongoErr(err)
	}
	columns, rows := commandRows(out)
	if cmd.values != "" {
		if list, ok := bsonMap(out)[cmd.values].([]any); ok {
			columns, rows = docsRows(list)
		}
	}
	name := commandName(cmd.command)
	res := sqldb.StatementResult{
		Columns:    columns,
		Rows:       rows,
		RowCount:   int64(len(rows)),
		ElapsedMS:  time.Since(start).Milliseconds(),
		Statement:  text,
		CommandTag: commandTag(name, out, len(rows)),
	}
	if cursorHasMore(out) {
		res.Truncated = true
		res.RowLimit = len(rows)
	}
	return res, nil
}

// commandTag summarises a command's outcome the way the SQL editors do:
// documents returned, or documents a write touched.
func commandTag(name string, out bson.M, rows int) string {
	count := func(key string) (int64, bool) {
		switch v := out[key].(type) {
		case int32:
			return int64(v), true
		case int64:
			return v, true
		case float64:
			return int64(v), true
		}
		return 0, false
	}
	switch name {
	case "insert", "delete":
		if n, ok := count("n"); ok {
			return name + " " + strconv.FormatInt(n, 10)
		}
	case "update":
		n, _ := count("n")
		modified, _ := count("nModified")
		return fmt.Sprintf("update %d matched, %d modified", n, modified)
	case "count":
		if n, ok := count("n"); ok {
			return "count " + strconv.FormatInt(n, 10)
		}
	case "find", "aggregate", "listCollections", "listIndexes", "distinct", "listDatabases":
		return fmt.Sprintf("%s %d", name, rows)
	}
	return name
}

func commandAuditParams(names []string, raw string, result sqldb.QueryResult, err error) map[string]string {
	params := map[string]string{"command": strings.Join(names, ","), "hash": sqldb.QueryHash(raw)}
	if result.ElapsedMS > 0 {
		params["elapsedMs"] = strconv.FormatInt(result.ElapsedMS, 10)
	}
	if err != nil {
		params["error"] = plugin.UserMessage(err)
	}
	return params
}
