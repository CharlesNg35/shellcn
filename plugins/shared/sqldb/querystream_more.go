package sqldb

import (
	"context"
	"encoding/json"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// RowCursor is implemented by connections that can leave a read's remaining
// rows in a server-side cursor instead of draining or stopping it.
type RowCursor interface {
	// FetchMore returns the next page of at most limit rows of the cursor
	// named by a StatementResult.Cursor. The result's Cursor is empty once
	// the rows are exhausted.
	FetchMore(ctx context.Context, cursor string, limit int) (StatementResult, error)
}

// ErrRowsGone answers a fetch-more for a cursor that no longer exists.
var ErrRowsGone = plugin.Explain(plugin.ErrConflict, "These rows are no longer available: the transaction ended or another statement ran. Run the query again.")

func (q QueryStream) fetchMore(parent context.Context, conn QueryConn, req QueryRequest) (QueryResult, error) {
	cursor, ok := conn.(RowCursor)
	if !ok || conn.Broken() {
		return QueryResult{RequestID: req.RequestID}, ErrRowsGone
	}
	timeout := q.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if q.Requests != nil {
		q.Requests.Track(req.RequestID, cancel)
		defer q.Requests.Untrack(req.RequestID)
	}
	res, err := cursor.FetchMore(ctx, req.FetchMore, q.RowLimit)
	if err != nil {
		return QueryResult{RequestID: req.RequestID}, err
	}
	res.Rows = q.MaskedColumns.MaskSourcedRows(res.Columns, res.SourceColumns, res.Rows)
	return QueryResult{
		RequestID:  req.RequestID,
		FetchMore:  req.FetchMore,
		Statements: []StatementResult{res},
		RowCount:   res.RowCount,
		ElapsedMS:  res.ElapsedMS,
		Statement:  res.Statement,
	}, nil
}

// serveFetchMore answers a fetch-more request with the next page, audited as
// a read of the statement the cursor belongs to.
func (q QueryStream) serveFetchMore(parent context.Context, rc *plugin.RequestContext, enc *json.Encoder, conn QueryConn, req QueryRequest) error {
	result, err := q.fetchMore(parent, conn, req)
	params := AuditParams(QueryAudit{
		Query:        result.Statement,
		Statements:   []string{result.Statement},
		ReadOnlyMode: q.ReadOnly,
		RowCount:     result.RowCount,
		ElapsedMS:    result.ElapsedMS,
	})
	params["fetch_more"] = "true"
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
		frame.InTransaction = conn != nil && inTransaction(conn)
		frame.TransactionPrepared = conn != nil && transactionPrepared(conn)
		return enc.Encode(frame)
	}
	result.InTransaction = inTransaction(conn)
	result.TransactionPrepared = transactionPrepared(conn)
	return enc.Encode(result)
}
