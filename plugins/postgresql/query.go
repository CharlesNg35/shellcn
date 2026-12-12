package postgresql

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

var cancelQuery = sqldb.CancelHandler(func(rc *plugin.RequestContext) (*sqldb.RequestRegistry, error) {
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	return s.requests, nil
})

func completionRoute(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	items := []sqldb.CompletionItem{
		{Label: "SELECT", Type: "keyword"},
		{Label: "FROM", Type: "keyword"},
		{Label: "WHERE", Type: "keyword"},
		{Label: "ORDER BY", Type: "keyword"},
		{Label: "GROUP BY", Type: "keyword"},
		{Label: "LIMIT", Type: "keyword"},
		{Label: "INSERT", Type: "keyword"},
		{Label: "UPDATE", Type: "keyword"},
		{Label: "DELETE", Type: "keyword"},
		{Label: "CREATE TABLE", Type: "keyword"},
		{Label: "ALTER TABLE", Type: "keyword"},
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT n.nspname AS schema, c.relname AS relation, c.relkind::text AS kind, a.attname AS column
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema' AND c.relkind IN ('r','p','v','m')
ORDER BY n.nspname, c.relname, a.attnum
LIMIT 2000`, nil)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	add := func(item sqldb.CompletionItem) {
		key := item.Type + ":" + item.Label + ":" + item.Detail
		if seen[key] {
			return
		}
		seen[key] = true
		items = append(items, item)
	}
	for _, r := range rows {
		schema := fmt.Sprint(r["schema"])
		relation := fmt.Sprint(r["relation"])
		kind := "table"
		if k := fmt.Sprint(r["kind"]); k == "v" || k == "m" {
			kind = "view"
		}
		add(sqldb.CompletionItem{Label: schema, Type: "namespace", Detail: "schema"})
		add(sqldb.CompletionItem{Label: relation, Type: kind, Detail: schema, Apply: sqldb.QuoteIdent(schema) + "." + sqldb.QuoteIdent(relation)})
		if column := fmt.Sprint(r["column"]); column != "" && column != "<nil>" {
			add(sqldb.CompletionItem{Label: column, Type: "property", Detail: schema + "." + relation})
		}
	}
	return items, nil
}

func queryStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := pgSession(rc)
	if err != nil {
		return err
	}
	database := paramOf(rc, "database")
	return sqldb.QueryStream{
		Syntax:         sqldb.PostgresSyntax,
		ReadOnly:       s.opts.ReadOnly,
		RequireConfirm: s.opts.RequireConfirm,
		ConfirmMessage: "This PostgreSQL statement can change data or schema. Review it before running.",
		Timeout:        s.opts.QueryTimeout,
		RowLimit:       s.opts.RowLimit,
		RedactPatterns: s.opts.RedactPatterns,
		Requests:       s.requests,
		Open: func(ctx context.Context) (sqldb.QueryConn, error) {
			return s.openQueryConn(ctx, database)
		},
	}.Serve(rc, client)
}

// queryConn is a dedicated connection outside the browse pools, so a tab's
// transaction or session settings never leak into other tabs or grid reads.
type queryConn struct {
	conn *pgx.Conn
	// ownTx is set while a statement runs in the read-only transaction this
	// connection opened itself, which a row-limit cancel may abort.
	ownTx bool
}

func (s *Session) openQueryConn(ctx context.Context, database string) (*queryConn, error) {
	cfg, err := s.connConfig(database)
	if err != nil {
		return nil, err
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("%w: open PostgreSQL query connection: %v", plugin.ErrUnavailable, err)
	}
	return &queryConn{conn: conn}, nil
}

func (c *queryConn) Broken() bool { return c.conn.IsClosed() }

func (c *queryConn) InTransaction() bool { return c.conn.PgConn().TxStatus() != 'I' }

// BeginReadOnly opens the read-only transaction a read-only statement runs
// in; inside it transaction_read_only cannot be switched off.
func (c *queryConn) BeginReadOnly(ctx context.Context) error {
	if _, err := c.conn.Exec(ctx, "BEGIN TRANSACTION READ ONLY"); err != nil {
		return pgErr(err)
	}
	c.ownTx = true
	return nil
}

// EndReadOnly rolls the statement's transaction back and drops any
// session-level advisory lock, which a rollback keeps.
func (c *queryConn) EndReadOnly() error {
	c.ownTx = false
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.conn.Exec(ctx, "ROLLBACK"); err != nil {
		return err
	}
	_, err := c.conn.Exec(ctx, "SELECT pg_advisory_unlock_all()")
	return err
}

func (c *queryConn) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.conn.Close(ctx)
}

const limitSavepoint = "shellcn_row_limit"

// Run streams at most limit rows. Past the limit a read-only statement is
// cancelled server-side instead of draining the rest. Inside the user's own
// transaction it runs under a savepoint, so the cancel only rolls back to it.
// A writing statement is never cancelled: that would undo its changes.
func (c *queryConn) Run(ctx context.Context, statement string, limit int) (sqldb.StatementResult, error) {
	start := time.Now()
	stmtCtx, stop := context.WithCancel(ctx)
	defer stop()
	canStop := sqldb.Classify(sqldb.PostgresSyntax, statement).ReadOnly
	savepoint := canStop && !c.ownTx && c.conn.PgConn().TxStatus() == 'T' && !sqldb.IsTransactionControl(sqldb.PostgresSyntax, statement)
	if savepoint {
		if _, err := c.conn.Exec(ctx, "SAVEPOINT "+limitSavepoint); err != nil {
			return sqldb.StatementResult{}, pgErr(err)
		}
	}
	canStop = canStop && (c.ownTx || savepoint || c.conn.PgConn().TxStatus() == 'I')
	res, stopped, err := c.read(stmtCtx, stop, statement, limit, canStop)
	if savepoint && (err == nil || stopped) {
		if stopped {
			if _, err := c.conn.Exec(ctx, "ROLLBACK TO SAVEPOINT "+limitSavepoint); err != nil {
				return sqldb.StatementResult{}, pgErr(err)
			}
		}
		if _, err := c.conn.Exec(ctx, "RELEASE SAVEPOINT "+limitSavepoint); err != nil {
			return sqldb.StatementResult{}, pgErr(err)
		}
	}
	stoppedAtLimit := stopped && ctx.Err() == nil && cancelledByUs(err)
	if err != nil && !stoppedAtLimit {
		return sqldb.StatementResult{}, pgErr(err)
	}
	res.ElapsedMS = time.Since(start).Milliseconds()
	return res, nil
}

// read collects up to limit rows; past it, it calls stop when canStop and
// otherwise drains the remainder.
func (c *queryConn) read(ctx context.Context, stop context.CancelFunc, statement string, limit int, canStop bool) (sqldb.StatementResult, bool, error) {
	rows, err := c.conn.Query(ctx, statement, pgx.QueryExecModeDescribeExec, textResultFormats)
	if err != nil {
		return sqldb.StatementResult{}, false, err
	}
	defer rows.Close()
	out := sqldb.StatementResult{
		Statement:   statement,
		Columns:     fieldNames(rows.FieldDescriptions()),
		ColumnTypes: columnTypes(c.conn.TypeMap(), rows),
		RowLimit:    limit,
	}
	stopped := false
	for rows.Next() {
		if len(out.Rows) >= limit {
			out.Truncated = true
			if canStop {
				stopped = true
				stop()
			}
			break
		}
		values, err := rowValues(rows)
		if err != nil {
			return sqldb.StatementResult{}, false, err
		}
		out.Rows = append(out.Rows, values)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, stopped, err
	}
	tag := rows.CommandTag()
	out.CommandTag = tag.String()
	out.RowCount = tag.RowsAffected()
	if out.Truncated || (out.RowCount == 0 && len(out.Rows) > 0) {
		out.RowCount = int64(len(out.Rows))
		out.CommandTag = ""
	}
	return out, stopped, nil
}

func cancelledByUs(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, context.Canceled) || (errors.As(err, &pgErr) && pgErr.Code == "57014")
}
