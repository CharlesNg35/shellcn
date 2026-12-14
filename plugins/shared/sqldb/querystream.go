package sqldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// QueryConn is one database connection pinned to a query-editor stream, so
// transactions, SET/USE and temporary tables persist between runs of a tab.
type QueryConn interface {
	// Run executes one statement and returns at most limit rows; a larger
	// result is cut off server-side and reported as truncated. Cancelling ctx
	// must stop the statement on the server and keep the connection usable.
	Run(ctx context.Context, statement string, limit int) (StatementResult, error)
	// Broken reports a connection that can no longer run statements.
	Broken() bool
	Close() error
}

// Terminator is implemented by connections that can be ended from outside.
// A statement still running terminateGrace after its cancel or timeout
// ignored the cancel (a procedure's exception handler can swallow it), so its
// connection is ended: the statement stops on the server, Run returns, and
// the next statement opens a new connection. Terminate can race with Run
// returning, so it must do nothing when no statement is running.
type Terminator interface {
	Terminate()
}

var terminateGrace = 5 * time.Second

// watchCancel terminates conn when the statement run under ctx outlives its
// cancellation by terminateGrace; the returned func ends the watch.
func watchCancel(ctx context.Context, conn QueryConn) func() {
	t, ok := conn.(Terminator)
	if !ok {
		return func() {}
	}
	finished := make(chan struct{})
	plugin.Go("sql statement terminate", func() {
		select {
		case <-ctx.Done():
		case <-finished:
			return
		}
		grace := time.NewTimer(terminateGrace)
		defer grace.Stop()
		select {
		case <-grace.C:
			t.Terminate()
		case <-finished:
		}
	})
	return sync.OnceFunc(func() { close(finished) })
}

// TransactionState is implemented by connections that know whether a
// transaction is open, so the editor can warn before it is lost.
type TransactionState interface {
	InTransaction() bool
}

// PreparedState is implemented by connections that can leave a prepared
// transaction which outlives the session instead of being rolled back.
type PreparedState interface {
	TransactionPrepared() bool
}

// ReadOnlyScope is implemented by connections that can run a statement inside
// a read-only transaction. In read-only mode every statement is wrapped in its
// own, so a write the classifier misses still fails on the server, the
// session's read-only defaults cannot be switched off for later statements,
// and the row limit can still stop the statement on the server.
type ReadOnlyScope interface {
	BeginReadOnly(ctx context.Context) error
	EndReadOnly() error
}

func inTransaction(conn QueryConn) bool {
	state, ok := conn.(TransactionState)
	return ok && state.InTransaction()
}

func transactionPrepared(conn QueryConn) bool {
	state, ok := conn.(PreparedState)
	return ok && state.TransactionPrepared()
}

// QueryStream serves a query-editor WebSocket: each frame is a QueryRequest,
// answered by one result or error frame carrying the same requestId. Error
// text follows plugin.PublicError, so a driver's errors must be typed (as
// DriverError does) to read as they are.
type QueryStream struct {
	Syntax         Syntax
	ReadOnly       bool
	RequireConfirm bool
	ConfirmMessage string
	Timeout        time.Duration
	RowLimit       int
	MaskedColumns  plugin.ColumnMask
	Requests       *RequestRegistry
	Open           func(ctx context.Context) (QueryConn, error)
	// Locate finds where a driver error points inside the failed statement.
	Locate func(err error, statement string) (ErrorLocation, bool)
	// Explainer serves explain requests; without one they are not supported.
	Explainer Explainer
	// Transactions offers manual commit: the connection reports whether a
	// transaction is open, and requests may ask for one to be opened.
	Transactions bool
}

// QueryStreamInfo is the first frame of a query-editor stream: what the
// session allows, so the editor shows the read-only badge and the commit mode.
type QueryStreamInfo struct {
	Info StreamInfo `json:"info"`
}

type StreamInfo struct {
	ReadOnly     bool `json:"readOnly"`
	Transactions bool `json:"transactions"`
	RowLimit     int  `json:"rowLimit,omitempty"`
}

// QueryErrorFrame is sent when a request fails or needs confirmation.
type QueryErrorFrame struct {
	RequestID            string `json:"requestId,omitempty"`
	Error                string `json:"error"`
	RequiresConfirmation bool   `json:"requiresConfirmation,omitempty"`
	ConfirmMessage       string `json:"confirmMessage,omitempty"`
	StatementIndex       *int   `json:"statementIndex,omitempty"`
	// StatementRange is where the failed statement sits in the request query,
	// ErrorRange the part of it the error points at.
	StatementRange      *TextRange        `json:"statementRange,omitempty"`
	ErrorRange          *TextRange        `json:"errorRange,omitempty"`
	Statements          []StatementResult `json:"statements,omitempty"`
	InTransaction       bool              `json:"inTransaction,omitempty"`
	TransactionPrepared bool              `json:"transactionPrepared,omitempty"`
}

// QueryProgressFrame is sent while a statement is read past the row limit:
// the statements so far, the last one holding the rows kept, and how many
// rows were read in total.
type QueryProgressFrame struct {
	RequestID  string            `json:"requestId,omitempty"`
	Progress   bool              `json:"progress"`
	Statements []StatementResult `json:"statements"`
	RowsRead   int64             `json:"rowsRead"`
}

type queryError struct {
	err       error
	index     int
	completed []StatementResult
}

func (e *queryError) Error() string { return e.err.Error() }
func (e *queryError) Unwrap() error { return e.err }

// ErrNeedsConfirmation marks a request held back until the user confirms it.
var ErrNeedsConfirmation = plugin.ErrNeedsConfirmation

// Serve owns its pinned connection: only this goroutine runs statements on it
// and closes it, since database connections are not safe for concurrent use.
// A closing session cancels the running request and closes the client, and
// Serve closes the connection on its way out.
func (q QueryStream) Serve(rc *plugin.RequestContext, client plugin.ClientStream) error {
	var conn QueryConn
	release := func() {
		if conn != nil {
			_ = conn.Close()
			conn = nil
		}
	}
	defer release()
	if q.Requests.isClosed() {
		return errSessionClosed
	}
	sessionDone := q.Requests.done()
	// Closing the client unblocks a write to a peer that stopped reading, so
	// the connection and its transaction locks are released promptly.
	plugin.Go("sql stream close", func() {
		select {
		case <-sessionDone:
			_ = client.Close()
		case <-client.Context().Done():
		}
	})
	enc := json.NewEncoder(client)
	info := StreamInfo{ReadOnly: q.ReadOnly, Transactions: q.Transactions && !q.ReadOnly, RowLimit: q.RowLimit}
	if err := enc.Encode(QueryStreamInfo{Info: info}); err != nil {
		return err
	}
	requests := readRequests(client)
	for {
		var req QueryRequest
		select {
		case <-sessionDone:
			_ = client.Close()
			return nil
		case <-client.Context().Done():
			return nil
		case next, ok := <-requests:
			if !ok {
				return nil
			}
			if next.err != nil {
				if err := enc.Encode(QueryErrorFrame{Error: plugin.InvalidQueryRequest}); err != nil || next.fatal {
					return err
				}
				continue
			}
			req = next.req
		}
		if req.RequestID == "" {
			req.RequestID = uuid.NewString()
		}
		spans, err := q.selectStatements(req)
		if err != nil {
			if err := enc.Encode(QueryErrorFrame{RequestID: req.RequestID, Error: q.publicError(rc, err)}); err != nil {
				return err
			}
			continue
		}
		statements := make([]string, len(spans))
		for i, sp := range spans {
			statements[i] = sp.Text
		}
		if conn != nil && conn.Broken() {
			release()
		}
		if conn == nil && len(statements) > 0 && q.Open != nil {
			opened, err := q.open(client.Context())
			if err != nil {
				if err := enc.Encode(QueryErrorFrame{RequestID: req.RequestID, Error: q.publicError(rc, err)}); err != nil {
					return err
				}
				continue
			}
			conn = opened
		}
		progress := func(frame QueryProgressFrame) { _ = enc.Encode(frame) }
		run := statements
		if req.Explain != "" {
			run, err = q.explainStatements(statements, req.Explain)
		}
		var result QueryResult
		wasOpen := inTransaction(conn)
		if err == nil {
			result, err = q.execute(client.Context(), conn, req, run, progress)
		}
		if err == nil && req.Explain != "" {
			result, err = q.explainResult(result, req.Explain)
		}
		if isClosed(sessionDone) {
			_ = client.Close()
			return nil
		}
		auditQuery := req.Query
		if req.Cursor != nil || req.Explain != "" {
			auditQuery = strings.Join(run, ";\n")
		}
		params := AuditParams(QueryAudit{
			Query:          auditQuery,
			Statements:     run,
			Confirmed:      req.Confirm,
			ReadOnlyMode:   q.ReadOnly,
			RequiresReview: StatementsNeedConfirmation(q.Syntax, run),
			RowCount:       result.RowCount,
			ElapsedMS:      result.ElapsedMS,
			CommandTag:     result.CommandTag,
		})
		var message string
		if err != nil {
			var ref string
			if message, ref = plugin.PublicError(err, nil); ref != "" {
				params["ref"] = ref
			}
		}
		rc.Audit(queryAuditResult(err), params, err)
		if err != nil {
			frame := q.errorFrame(req.RequestID, err, message)
			if frame.RequiresConfirmation && req.Explain == ExplainAnalyze {
				frame.ConfirmMessage = analyzeConfirmMessage
			}
			q.locateError(&frame, req.Query, spans, run, err)
			frame.InTransaction = conn != nil && inTransaction(conn)
			frame.TransactionPrepared = conn != nil && transactionPrepared(conn)
			if err := enc.Encode(frame); err != nil {
				return err
			}
			continue
		}
		placeStatements(result.Statements, req.Query, spans)
		result.InTransaction = inTransaction(conn)
		result.TransactionPrepared = transactionPrepared(conn)
		if wasOpen {
			result.Notice = implicitCommitNotice(q.Syntax, run)
		}
		if err := enc.Encode(result); err != nil {
			return err
		}
	}
}

type decodedRequest struct {
	req QueryRequest
	err error
	// fatal marks invalid JSON, after which the decoder cannot resynchronise;
	// a well-formed frame of the wrong shape is only skipped.
	fatal bool
}

// readRequests decodes request frames on its own goroutine, so Serve can stop
// waiting for the next frame when the session closes.
func readRequests(client plugin.ClientStream) <-chan decodedRequest {
	out := make(chan decodedRequest)
	plugin.Go("sql stream requests", func() {
		defer close(out)
		dec := json.NewDecoder(client)
		for {
			var raw json.RawMessage
			err := dec.Decode(&raw)
			if err != nil && (errors.Is(err, io.EOF) || client.Context().Err() != nil) {
				return
			}
			next := decodedRequest{err: err, fatal: err != nil}
			if err == nil {
				next.err = json.Unmarshal(raw, &next.req)
			}
			select {
			case out <- next:
			case <-client.Context().Done():
				return
			}
			if next.fatal {
				return
			}
		}
	})
	return out
}

// open connects unless the session has closed.
func (q QueryStream) open(ctx context.Context) (QueryConn, error) {
	if q.Requests.isClosed() {
		return nil, errSessionClosed
	}
	conn, err := q.Open(ctx)
	if err != nil {
		return nil, err
	}
	if q.Requests.isClosed() {
		_ = conn.Close()
		return nil, errSessionClosed
	}
	return conn, nil
}

var errSessionClosed = fmt.Errorf("%w: the connection was closed; reconnect to run queries", plugin.ErrUnavailable)

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// publicError is the text for a failure outside a run; an internal one is
// audited under the ref it shows.
func (q QueryStream) publicError(rc *plugin.RequestContext, err error) string {
	message, ref := plugin.PublicError(err, nil)
	if ref != "" {
		rc.Audit(plugin.AuditError, map[string]string{"ref": ref}, err)
	}
	return message
}

func (q QueryStream) errorFrame(requestID string, err error, message string) QueryErrorFrame {
	frame := QueryErrorFrame{RequestID: requestID, Error: message}
	if errors.Is(err, ErrNeedsConfirmation) {
		frame.RequiresConfirmation = true
		frame.ConfirmMessage = q.ConfirmMessage
	}
	var qe *queryError
	if errors.As(err, &qe) {
		index := qe.index
		frame.StatementIndex = &index
		frame.Statements = qe.completed
	}
	return frame
}

func (q QueryStream) execute(parent context.Context, conn QueryConn, req QueryRequest, statements []string, progress func(QueryProgressFrame)) (QueryResult, error) {
	if len(statements) == 0 {
		return QueryResult{}, fmt.Errorf("%w: query is empty", plugin.ErrInvalidInput)
	}
	if q.ReadOnly && !StatementsReadOnly(q.Syntax, statements) {
		return QueryResult{}, fmt.Errorf("%w: read-only mode blocks write statements", plugin.ErrForbidden)
	}
	scope, scoped := conn.(ReadOnlyScope)
	scoped = scoped && q.ReadOnly
	if scoped {
		for _, st := range statements {
			if IsTransactionControl(q.Syntax, st) {
				return QueryResult{}, fmt.Errorf("%w: read-only mode runs each statement in its own read-only transaction; transaction control is not available", plugin.ErrForbidden)
			}
		}
	}
	if q.RequireConfirm && !req.Confirm && StatementsNeedConfirmation(q.Syntax, statements) {
		return QueryResult{}, ErrNeedsConfirmation
	}
	timeout := q.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, release := q.Requests.begin(parent, timeout, req.RequestID)
	defer release()
	run := func(st string) (StatementResult, error) {
		defer watchCancel(ctx, conn)()
		if !scoped {
			return conn.Run(ctx, st, q.RowLimit)
		}
		if err := scope.BeginReadOnly(ctx); err != nil {
			return StatementResult{}, err
		}
		res, err := conn.Run(ctx, st, q.RowLimit)
		if endErr := scope.EndReadOnly(); err == nil {
			err = endErr
		}
		return res, err
	}
	if q.opensTransaction(conn, req, statements) {
		if _, err := conn.Run(ctx, q.Syntax.BeginStatement(), 0); err != nil {
			return QueryResult{RequestID: req.RequestID}, &queryError{err: err, index: 0}
		}
	}
	results := make([]StatementResult, 0, len(statements))
	if progress != nil {
		ctx = WithDrainReporter(ctx, func(kept StatementResult, rowsRead int64) {
			kept.Rows = q.MaskedColumns.MaskSourcedRows(kept.Columns, kept.SourceColumns, kept.Rows)
			progress(QueryProgressFrame{
				RequestID:  req.RequestID,
				Progress:   true,
				Statements: append(append([]StatementResult(nil), results...), kept),
				RowsRead:   rowsRead,
			})
		})
	}
	for i, st := range statements {
		res, err := run(st)
		if err != nil {
			wasCancelled := errors.Is(context.Cause(ctx), plugin.ErrCancelled)
			// A statement stopped while it was read past the row limit did not
			// complete, but the rows already kept are still shown.
			partial := res.Truncated && len(res.Rows) > 0
			tail := ""
			if partial {
				maskResult(&res, q.MaskedColumns)
				results = append(results, res)
				tail = fmt.Sprintf(" while reading past the row limit; the statement did not complete, the first %d rows are shown", len(res.Rows))
			}
			switch {
			case wasCancelled:
				err = fmt.Errorf("%w: query cancelled%s", plugin.ErrUnavailable, tail)
			case errors.Is(ctx.Err(), context.DeadlineExceeded):
				err = fmt.Errorf("%w: query timed out after %s%s", plugin.ErrUnavailable, timeout, tail)
			}
			return QueryResult{RequestID: req.RequestID}, &queryError{err: err, index: i, completed: results}
		}
		maskResult(&res, q.MaskedColumns)
		results = append(results, res)
	}
	out := QueryResult{RequestID: req.RequestID, Statements: results}
	last := results[len(results)-1]
	out.Columns = last.Columns
	out.ColumnTypes = last.ColumnTypes
	out.Rows = last.Rows
	out.RowCount = last.RowCount
	out.ElapsedMS = last.ElapsedMS
	out.Statement = last.Statement
	out.CommandTag = last.CommandTag
	out.Truncated = last.Truncated
	out.RowLimit = last.RowLimit
	return out, nil
}

func maskResult(res *StatementResult, mask plugin.ColumnMask) {
	res.Rows = mask.MaskSourcedRows(res.Columns, res.SourceColumns, res.Rows)
	for i := range res.More {
		maskResult(&res.More[i], mask)
	}
}

// opensTransaction reports a manual-commit request that needs a transaction
// opened first: none is open and the request does not manage one itself.
func (q QueryStream) opensTransaction(conn QueryConn, req QueryRequest, statements []string) bool {
	if !req.ManualCommit || !q.Transactions || q.ReadOnly || req.Explain == ExplainPlan {
		return false
	}
	if _, ok := conn.(TransactionState); !ok || inTransaction(conn) {
		return false
	}
	return TransactionEffect(q.Syntax, statements[0]) == TxNone && !IsTransactionControl(q.Syntax, statements[0])
}

// beginKeyword names a statement that starts a transaction; MySQL commits
// the open one first, since transactions do not nest.
func beginKeyword(syntax Syntax, statement string) string {
	for _, t := range tokenize(syntax, statement) {
		if t.kind == tokWord {
			if w := t.upper(); w != "START" {
				return w
			}
			return "START TRANSACTION"
		}
	}
	return ""
}

// implicitCommitNotice explains a transaction the database committed on its
// own, so manual commit never ends one silently.
func implicitCommitNotice(syntax Syntax, statements []string) string {
	for _, statement := range statements {
		lead := ImplicitCommit(syntax, statement)
		if TransactionEffect(syntax, statement) == TxBegins {
			if syntax != MySQLSyntax {
				return ""
			}
			lead = beginKeyword(syntax, statement)
		} else if IsTransactionControl(syntax, statement) && lead == "" {
			return ""
		}
		if lead != "" {
			return lead + " committed the open transaction: the database commits it implicitly before this statement, so Roll back can no longer undo the earlier changes."
		}
	}
	return ""
}

func queryAuditResult(err error) plugin.AuditResult {
	return plugin.AuditResultFor(err, plugin.ErrorIs(ErrNeedsConfirmation))
}

// RequestRegistry is a session's view of its query editors: it tracks running
// requests by id, so a cancel can target one request instead of every query of
// the connection, and ends every editor stream when the session closes.
type RequestRegistry struct {
	running plugin.Running[string]
}

func NewRequestRegistry() *RequestRegistry { return &RequestRegistry{} }

// Close cancels every running request, ends every editor stream (each closes
// its own connection) and refuses new connections. A session calls it from
// its own Close.
func (r *RequestRegistry) Close() { r.running.Close() }

func (r *RequestRegistry) done() <-chan struct{} {
	if r == nil {
		return nil
	}
	return r.running.Done()
}

func (r *RequestRegistry) isClosed() bool {
	return r != nil && r.running.Closed()
}

// begin derives a request's context, bounded by timeout and tracked under id
// until release; on a closed session it is cancelled at once.
func (r *RequestRegistry) begin(parent context.Context, timeout time.Duration, id string) (context.Context, func()) {
	if r == nil {
		return context.WithTimeout(parent, timeout)
	}
	return r.running.BeginWith(parent, timeout, id)
}

// Cancel stops the identified request. An empty id matches nothing.
func (r *RequestRegistry) Cancel(id string) bool {
	if id == "" {
		return false
	}
	return len(r.running.Cancel(func(v string) bool { return v == id })) > 0
}

// CancelRequest is the body of a query cancel route.
type CancelRequest struct {
	RequestID string `json:"requestId"`
}

// CancelHandler builds the cancel route handler for a plugin's registry.
func CancelHandler(registry func(*plugin.RequestContext) (*RequestRegistry, error)) func(*plugin.RequestContext) (any, error) {
	return func(rc *plugin.RequestContext) (any, error) {
		reg, err := registry(rc)
		if err != nil {
			return nil, err
		}
		var body CancelRequest
		if err := rc.Bind(&body); err != nil {
			return nil, err
		}
		if body.RequestID == "" {
			return nil, fmt.Errorf("%w: requestId is required", plugin.ErrInvalidInput)
		}
		return map[string]bool{"ok": reg.Cancel(body.RequestID)}, nil
	}
}
