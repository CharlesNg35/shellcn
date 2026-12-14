package postgresql

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
)

// resultCursor is the one cursor a query connection keeps open: the rest of
// the last read run inside the user's transaction.
const resultCursor = "shellcn_rows"

type openCursor struct {
	id        string
	statement string
	columns   []string
	types     []string
	sources   []string
	// next is the row read ahead to learn whether more remain.
	next []any
}

var cursorLeads = map[string]bool{"SELECT": true, "WITH": true, "VALUES": true, "TABLE": true}

var (
	lockingClause = regexp.MustCompile(`(?i)\bFOR\s+(NO\s+KEY\s+UPDATE|UPDATE|KEY\s+SHARE|SHARE)\b`)
	calledName    = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_$]*)\s*\(`)
)

// pagesInCursor reports a read inside the user's own transaction that can be
// declared as a cursor: rows past the limit are then neither computed nor
// drained, and nothing is cancelled into an aborted transaction. A cursor
// runs its query only as far as it is fetched, so a read that locks rows or
// calls a volatile user function keeps running to the end instead.
func (c *queryConn) pagesInCursor(ctx context.Context, statement string) bool {
	if c.ownTx || c.conn.PgConn().TxStatus() != 'T' {
		return false
	}
	class := sqldb.Classify(sqldb.PostgresSyntax, statement)
	if !class.ReadOnly || !cursorLeads[class.Keyword] || lockingClause.MatchString(statement) {
		return false
	}
	return !c.callsVolatileUserFunction(ctx, statement)
}

func (c *queryConn) callsVolatileUserFunction(ctx context.Context, statement string) bool {
	var names []string
	for _, m := range calledName.FindAllStringSubmatch(statement, -1) {
		names = append(names, strings.ToLower(m[1]))
	}
	if len(names) == 0 {
		return false
	}
	var volatile bool
	err := c.conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE p.proname = ANY($1) AND p.provolatile = 'v' AND n.nspname NOT IN ('pg_catalog', 'information_schema'))`, names).Scan(&volatile)
	return err != nil || volatile
}

func (c *queryConn) runInCursor(ctx context.Context, statement string, limit int) (sqldb.StatementResult, error) {
	start := time.Now()
	sources := c.sourceColumns(ctx, statement)
	if _, err := c.conn.Exec(ctx, "DECLARE "+resultCursor+" NO SCROLL CURSOR FOR "+statement, pgx.QueryExecModeSimpleProtocol); err != nil {
		return sqldb.StatementResult{}, pgErr(err)
	}
	c.cursor = &openCursor{id: uuid.NewString(), statement: statement, sources: sources}
	res, err := c.fetchPage(ctx, limit)
	res.ElapsedMS = time.Since(start).Milliseconds()
	return res, err
}

// FetchMore returns the next page of the cursor the last read left open.
func (c *queryConn) FetchMore(ctx context.Context, id string, limit int) (sqldb.StatementResult, error) {
	if c.cursor == nil || c.cursor.id != id || c.conn.PgConn().TxStatus() != 'T' {
		c.cursor = nil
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
	rows, err := c.conn.Query(ctx, "FETCH FORWARD "+strconv.Itoa(limit+1-len(page))+" FROM "+resultCursor, pgx.QueryExecModeDescribeExec, textResultFormats)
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
	} else {
		c.closeCursor(ctx)
	}
	out.Rows = page
	out.RowCount = int64(len(page))
	return out, nil
}

// closeCursor drops the open cursor, if the transaction holding it is still
// usable; a finished or failed transaction has already freed it.
func (c *queryConn) closeCursor(ctx context.Context) {
	if c.cursor == nil {
		return
	}
	c.cursor = nil
	if c.conn.PgConn().TxStatus() == 'T' {
		_, _ = c.conn.Exec(ctx, "CLOSE "+resultCursor, pgx.QueryExecModeSimpleProtocol)
	}
}
