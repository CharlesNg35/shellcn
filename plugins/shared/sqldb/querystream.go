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
	defer func() {
		if conn != nil {
			_ = conn.Close()
		}
	}()
	dec := json.NewDecoder(client)
	enc := json.NewEncoder(client)
	for {
		var req QueryRequest
		if err := dec.Decode(&req); err != nil {
			if client.Context().Err() != nil || errors.Is(err, io.EOF) {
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
			_ = conn.Close()
			conn = nil
		}
		if conn == nil && len(statements) > 0 && q.Open != nil {
			opened, err := q.Open(client.Context())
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
			if err := enc.Encode(q.errorFrame(req.RequestID, err)); err != nil {
				return err
			}
			continue
		}
		if err := enc.Encode(result); err != nil {
			return err
		}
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

// RequestRegistry tracks running query requests so a cancel can target one
// request instead of every query of the connection.
type RequestRegistry struct {
	mu      sync.Mutex
	running map[string]func()
}

func NewRequestRegistry() *RequestRegistry {
	return &RequestRegistry{running: map[string]func(){}}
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

// Cancel stops the identified request, or every request when id is empty.
func (r *RequestRegistry) Cancel(id string) bool {
	r.mu.Lock()
	var fns []func()
	if id == "" {
		for key, fn := range r.running {
			fns = append(fns, fn)
			delete(r.running, key)
		}
	} else if fn, ok := r.running[id]; ok {
		fns = append(fns, fn)
		delete(r.running, id)
	}
	r.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
	return len(fns) > 0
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
		return map[string]bool{"ok": reg.Cancel(body.RequestID)}, nil
	}
}
