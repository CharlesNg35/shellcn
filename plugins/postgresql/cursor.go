package postgresql

import (
	"context"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
)

// cursorPrefix names the one cursor a query connection keeps open: the rest
// of the last read run inside the user's transaction. Each read gets its own
// name, so a cursor left behind can never collide with the next DECLARE.
const cursorPrefix = "shellcn_rows_"

type openCursor struct {
	id        string
	name      string
	statement string
	columns   []string
	types     []string
	sources   [][]string
	// next is the row read ahead to learn whether more remain.
	next []any
}

var cursorLeads = map[string]bool{"SELECT": true, "WITH": true, "VALUES": true, "TABLE": true}

var lockingClause = regexp.MustCompile(`(?i)\bFOR\s+(NO\s+KEY\s+UPDATE|UPDATE|KEY\s+SHARE|SHARE)\b`)

// pagesInCursor reports a read inside the user's own transaction that can be
// declared as a cursor: its first page comes back without computing the rest,
// and nothing is cancelled into an aborted transaction. A cursor runs its
// query only as far as it is fetched, so whatever the rest would do (a
// function that writes, from a view or by any name) is done by finishCursor
// before anything else runs in the transaction. Reads that lock rows keep
// running to the end at once, so their locks are held as soon as they answer.
func (c *queryConn) pagesInCursor(statement string) bool {
	if c.ownTx || c.conn.PgConn().TxStatus() != 'T' {
		return false
	}
	class := sqldb.Classify(sqldb.PostgresSyntax, statement)
	return class.ReadOnly && cursorLeads[class.Keyword] && !lockingClause.MatchString(statement)
}

func (c *queryConn) runInCursor(ctx context.Context, statement string, limit int) (sqldb.StatementResult, error) {
	start := time.Now()
	sources := c.sourceColumns(ctx, statement)
	c.cursorSeq++
	name := cursorPrefix + strconv.FormatUint(c.cursorSeq, 10)
	if _, err := c.conn.Exec(ctx, "DECLARE "+name+" NO SCROLL CURSOR FOR "+statement, pgx.QueryExecModeSimpleProtocol); err != nil {
		return sqldb.StatementResult{}, pgErr(err)
	}
	c.cursor = &openCursor{id: uuid.NewString(), name: name, statement: statement, sources: sources}
	res, err := c.fetchPage(ctx, limit)
	res.ElapsedMS = time.Since(start).Milliseconds()
	return res, err
}

// FetchMore returns the next page of the cursor the last read left open. A
// stale id leaves the open cursor as it is.
func (c *queryConn) FetchMore(ctx context.Context, id string, limit int) (sqldb.StatementResult, error) {
	if c.cursor == nil || c.conn.PgConn().TxStatus() != 'T' {
		c.cursor = nil
		return sqldb.StatementResult{}, sqldb.ErrRowsGone
	}
	if c.cursor.id != id {
		return sqldb.StatementResult{}, sqldb.ErrRowsGone
	}
	start := time.Now()
	res, err := c.fetchPage(ctx, limit)
	res.ElapsedMS = time.Since(start).Milliseconds()
	return res, err
}

// fetchPage reads up to limit rows, plus one ahead to tell whether the
// cursor has more; an exhausted cursor is closed.
func (c *queryConn) fetchPage(ctx context.Context, limit int) (sqldb.StatementResult, error) {
	cur := c.cursor
	var page [][]any
	if cur.next != nil {
		page = append(page, cur.next)
		cur.next = nil
	}
	rows, err := c.conn.Query(ctx, "FETCH FORWARD "+strconv.Itoa(limit+1-len(page))+" FROM "+cur.name, pgx.QueryExecModeDescribeExec, textResultFormats)
	if err != nil {
		c.cursor = nil
		return sqldb.StatementResult{}, pgErr(err)
	}
	if cur.columns == nil {
		cur.columns = fieldNames(rows.FieldDescriptions())
		cur.types = columnTypes(c.conn.TypeMap(), rows)
	}
	for rows.Next() {
		values, err := rowValues(rows)
		if err != nil {
			rows.Close()
			c.cursor = nil
			return sqldb.StatementResult{}, pgErr(err)
		}
		page = append(page, values)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		c.cursor = nil
		return sqldb.StatementResult{}, pgErr(err)
	}
	out := sqldb.StatementResult{
		Statement:     cur.statement,
		Columns:       cur.columns,
		ColumnTypes:   cur.types,
		SourceColumns: cur.sources,
		RowLimit:      limit,
	}
	if len(page) > limit {
		cur.next = page[limit]
		page = page[:limit]
		out.Truncated = true
		out.Cursor = cur.id
	} else if err := c.finishCursor(ctx, ""); err != nil {
		return sqldb.StatementResult{}, err
	}
	out.Rows = page
	out.RowCount = int64(len(page))
	return out, nil
}

// finishCursor runs the rest of the open cursor's query without sending its
// rows, then closes it, so everything the read does is done before the next
// statement, COMMIT included. A finished or failed transaction has already
// freed the cursor, and one about to be rolled back undoes the rest anyway.
func (c *queryConn) finishCursor(ctx context.Context, next string) error {
	cur := c.cursor
	if cur == nil {
		return nil
	}
	c.cursor = nil
	if c.conn.PgConn().TxStatus() != 'T' || rollsBack(next) {
		return nil
	}
	if _, err := c.conn.Exec(ctx, "MOVE FORWARD ALL IN "+cur.name+"; CLOSE "+cur.name, pgx.QueryExecModeSimpleProtocol); err != nil {
		return pgErr(err)
	}
	return nil
}

// rollsBack reports a statement that ends the transaction undoing all of it;
// ROLLBACK TO a savepoint keeps what came before.
func rollsBack(statement string) bool {
	if statement == "" || sqldb.TransactionEffect(sqldb.PostgresSyntax, statement) != sqldb.TxEnds {
		return false
	}
	kw := sqldb.Classify(sqldb.PostgresSyntax, statement).Keyword
	return kw == "ROLLBACK" || kw == "ABORT"
}
