package sqldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// TransactionState is implemented by connections that know whether a
// transaction is open, so the editor can warn before it is lost.
type TransactionState interface {
	InTransaction() bool
}

// ReadOnlyScope is implemented by connections that can run a request inside a
// read-only transaction. In read-only mode every request is wrapped in one, so
// a write the classifier misses still fails on the server, and the session's
// read-only defaults cannot be switched off for later requests.
type ReadOnlyScope interface {
	BeginReadOnly(ctx context.Context) error
	EndReadOnly() error
}

// onceConn makes Close idempotent: the stream and a closing session may both
// close the same pinned connection.
type onceConn struct {
	QueryConn
	once sync.Once
	err  error
}

func (c *onceConn) Close() error {
	c.once.Do(func() { c.err = c.QueryConn.Close() })
	return c.err
}

func inTransaction(conn QueryConn) bool {
	if inner, ok := conn.(*onceConn); ok {
		conn = inner.QueryConn
	}
	state, ok := conn.(TransactionState)
	return ok && state.InTransaction()
}

// QueryStream serves a query-editor WebSocket: each frame is a QueryRequest,
// answered by one result or error frame carrying the same requestId.
type QueryStream struct {
	Syntax         Syntax
	ReadOnly       bool
	RequireConfirm bool
	ConfirmMessage string
	Timeout        time.Duration
	RowLimit       int
	RedactPatterns []string
	Requests       *RequestRegistry
	Open           func(ctx context.Context) (QueryConn, error)
}

// QueryErrorFrame is sent when a request fails or needs confirmation.
type QueryErrorFrame struct {
	RequestID            string            `json:"requestId,omitempty"`
	Error                string            `json:"error"`
	RequiresConfirmation bool              `json:"requiresConfirmation,omitempty"`
	ConfirmMessage       string            `json:"confirmMessage,omitempty"`
	StatementIndex       *int              `json:"statementIndex,omitempty"`
	Statements           []StatementResult `json:"statements,omitempty"`
	InTransaction        bool              `json:"inTransaction,omitempty"`
}

type queryError struct {
	err       error
	index     int
	completed []StatementResult
}

func (e *queryError) Error() string { return e.err.Error() }
func (e *queryError) Unwrap() error { return e.err }

// ErrNeedsConfirmation marks a request held back until the user confirms it.
var ErrNeedsConfirmation = errors.New("statement requires confirmation")

func (q QueryStream) Serve(rc *plugin.RequestContext, client plugin.ClientStream) error {
	var conn QueryConn
	release := func() {
		if conn != nil {
			q.Requests.detach(conn)
			_ = conn.Close()
			conn = nil
		}
	}
	defer release()
	sessionDone := q.Requests.done()
	go func() {
		select {
		case <-sessionDone:
			_ = client.Close()
		case <-client.Context().Done():
		}
	}()
	dec := json.NewDecoder(client)
	enc := json.NewEncoder(client)
	for {
		var req QueryRequest
		if err := dec.Decode(&req); err != nil {
			if client.Context().Err() != nil || errors.Is(err, io.EOF) || isClosed(sessionDone) {
				return nil
			}
			if err := enc.Encode(QueryErrorFrame{Error: "Invalid query request."}); err != nil {
				return err
			}
			continue
		}
		if req.RequestID == "" {
			req.RequestID = uuid.NewString()
		}
		statements := SplitStatements(q.Syntax, req.Query)
		if conn != nil && conn.Broken() {
			release()
		}
		if conn == nil && len(statements) > 0 && q.Open != nil {
			opened, err := q.open(client.Context())
			if err != nil {
				if err := enc.Encode(QueryErrorFrame{RequestID: req.RequestID, Error: err.Error()}); err != nil {
					return err
				}
				continue
			}
			conn = opened
		}
		result, err := q.execute(client.Context(), conn, req, statements)
		rc.Audit(queryAuditResult(err), AuditParams(QueryAudit{
			Query:          req.Query,
			Statements:     statements,
			Confirmed:      req.Confirm,
			ReadOnlyMode:   q.ReadOnly,
			RequiresReview: StatementsNeedConfirmation(q.Syntax, statements),
			RowCount:       result.RowCount,
			ElapsedMS:      result.ElapsedMS,
			CommandTag:     result.CommandTag,
		}), err)
		if err != nil {
			frame := q.errorFrame(req.RequestID, err)
			frame.InTransaction = conn != nil && inTransaction(conn)
			if err := enc.Encode(frame); err != nil {
				return err
			}
			continue
		}
		result.InTransaction = inTransaction(conn)
		if err := enc.Encode(result); err != nil {
			return err
		}
	}
}

// open connects and registers the connection with the session, which closes
// it when the session ends; a closed session refuses new connections.
func (q QueryStream) open(ctx context.Context) (QueryConn, error) {
	if q.Requests.isClosed() {
		return nil, errSessionClosed
	}
	opened, err := q.Open(ctx)
	if err != nil {
		return nil, err
	}
	conn := &onceConn{QueryConn: opened}
	if err := q.Requests.attach(conn); err != nil {
		_ = conn.Close()
		return nil, err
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

func (q QueryStream) errorFrame(requestID string, err error) QueryErrorFrame {
	frame := QueryErrorFrame{RequestID: requestID, Error: err.Error()}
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

func (q QueryStream) execute(parent context.Context, conn QueryConn, req QueryRequest, statements []string) (QueryResult, error) {
	if len(statements) == 0 {
		return QueryResult{}, fmt.Errorf("%w: query is empty", plugin.ErrInvalidInput)
	}
	if q.ReadOnly && !StatementsReadOnly(q.Syntax, statements) {
		return QueryResult{}, fmt.Errorf("%w: read-only mode blocks write statements", plugin.ErrForbidden)
	}
	scope, scoped := conn.(ReadOnlyScope)
	if inner, ok := conn.(*onceConn); ok {
		scope, scoped = inner.QueryConn.(ReadOnlyScope)
	}
	scoped = scoped && q.ReadOnly
	if scoped {
		for _, st := range statements {
			if IsTransactionControl(q.Syntax, st) {
				return QueryResult{}, fmt.Errorf("%w: read-only mode runs each request in its own read-only transaction; transaction control is not available", plugin.ErrForbidden)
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
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cancelled := false
	var mu sync.Mutex
	stop := func() {
		mu.Lock()
		cancelled = true
		mu.Unlock()
		cancel()
	}
	if q.Requests != nil {
		q.Requests.Track(req.RequestID, stop)
		defer q.Requests.Untrack(req.RequestID)
	}
	if scoped {
		if err := scope.BeginReadOnly(ctx); err != nil {
			return QueryResult{RequestID: req.RequestID}, err
		}
		defer func() { _ = scope.EndReadOnly() }()
	}
	results := make([]StatementResult, 0, len(statements))
	for i, st := range statements {
		res, err := conn.Run(ctx, st, q.RowLimit)
		if err != nil {
			mu.Lock()
			wasCancelled := cancelled
			mu.Unlock()
			switch {
			case wasCancelled:
				err = fmt.Errorf("%w: query cancelled", plugin.ErrUnavailable)
			case errors.Is(ctx.Err(), context.DeadlineExceeded):
				err = fmt.Errorf("%w: query timed out after %s", plugin.ErrUnavailable, timeout)
			}
			return QueryResult{RequestID: req.RequestID}, &queryError{err: err, index: i, completed: results}
		}
		res.Rows = RedactRows(res.Columns, res.Rows, q.RedactPatterns)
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

func queryAuditResult(err error) plugin.AuditResult {
	switch {
	case err == nil:
		return plugin.AuditAllowed
	case errors.Is(err, ErrNeedsConfirmation), errors.Is(err, plugin.ErrForbidden):
		return plugin.AuditDenied
	default:
		return plugin.AuditError
	}
}

// RequestRegistry is a session's view of its query editors: it tracks running
// requests, so a cancel can target one request instead of every query of the
// connection, and the pinned connections, so closing the session ends them.
type RequestRegistry struct {
	mu      sync.Mutex
	running map[string]func()
	conns   map[QueryConn]struct{}
	closed  chan struct{}
}

func NewRequestRegistry() *RequestRegistry {
	return &RequestRegistry{running: map[string]func(){}, conns: map[QueryConn]struct{}{}, closed: make(chan struct{})}
}

// Close cancels every running request, closes every pinned connection and
// refuses new ones. A session calls it from its own Close.
func (r *RequestRegistry) Close() {
	r.mu.Lock()
	if isClosed(r.closed) {
		r.mu.Unlock()
		return
	}
	close(r.closed)
	fns := make([]func(), 0, len(r.running))
	for id, fn := range r.running {
		fns = append(fns, fn)
		delete(r.running, id)
	}
	conns := make([]QueryConn, 0, len(r.conns))
	for c := range r.conns {
		conns = append(conns, c)
		delete(r.conns, c)
	}
	r.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
	for _, c := range conns {
		_ = c.Close()
	}
}

func (r *RequestRegistry) done() <-chan struct{} {
	if r == nil {
		return nil
	}
	return r.closed
}

func (r *RequestRegistry) isClosed() bool {
	return r != nil && isClosed(r.closed)
}

func (r *RequestRegistry) attach(c QueryConn) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if isClosed(r.closed) {
		return errSessionClosed
	}
	r.conns[c] = struct{}{}
	return nil
}

func (r *RequestRegistry) detach(c QueryConn) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.conns, c)
	r.mu.Unlock()
}

func (r *RequestRegistry) Track(id string, cancel func()) {
	r.mu.Lock()
	r.running[id] = cancel
	r.mu.Unlock()
}

func (r *RequestRegistry) Untrack(id string) {
	r.mu.Lock()
	delete(r.running, id)
	r.mu.Unlock()
}

// Cancel stops the identified request. An empty id matches nothing.
func (r *RequestRegistry) Cancel(id string) bool {
	if id == "" {
		return false
	}
	r.mu.Lock()
	fn, ok := r.running[id]
	delete(r.running, id)
	r.mu.Unlock()
	if ok {
		fn()
	}
	return ok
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
