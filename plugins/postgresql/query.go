package postgresql

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"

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

func queryStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := pgSession(rc)
	if err != nil {
		return err
	}
	database := rc.ParamOrQuery("database")
	schema, err := pgIdent.Optional(rc.ParamOrQuery("schema"))
	if err != nil {
		return err
	}
	return sqldb.QueryStream{
		Syntax:         sqldb.PostgresSyntax,
		ReadOnly:       s.opts.ReadOnly,
		RequireConfirm: s.opts.RequireConfirm,
		ConfirmMessage: "This PostgreSQL statement can change data or schema. Review it before running.",
		Timeout:        s.opts.QueryTimeout,
		RowLimit:       s.opts.RowLimit,
		MaskedColumns:  s.opts.MaskedColumns,
		Requests:       s.requests,
		Locate:         locateError,
		Explainer:      explainer{},
		Transactions:   true,
		Open: func(ctx context.Context) (sqldb.QueryConn, error) {
			return s.openQueryConn(ctx, database, schema)
		},
	}.Serve(rc, client)
}

// queryConn is a dedicated connection outside the browse pools, so a tab's
// transaction or session settings never leak into other tabs or grid reads.
type queryConn struct {
	conn *pgx.Conn
	cfg  *pgx.ConnConfig
	// runMu guards running, so Terminate never ends a connection that has
	// gone back to idle.
	runMu   sync.Mutex
	running bool
	// attnames caches table columns by relation OID and attribute number,
	// to name the source column of an aliased result column.
	attnames map[uint32]map[uint16]string
	// rowColumns caches, by type OID, the columns of the table whose row
	// (or array of rows) the type is; nil for any other type.
	rowColumns map[uint32][]string
	// ownTx is set while a statement runs in the read-only transaction this
	// connection opened itself, the only place a row-limit cancel is safe.
	ownTx bool
}

// openQueryConn connects to database with schema first on the search path,
// so a console opened on a schema resolves its unqualified names there.
func (s *Session) openQueryConn(ctx context.Context, database, schema string) (*queryConn, error) {
	cfg, err := s.connConfig(database)
	if err != nil {
		return nil, err
	}
	// The socket deadline only backs up Terminate, which ends the backend
	// itself; a dropped socket alone would leave it running.
	cfg.BuildContextWatcherHandler = func(conn *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: conn, DeadlineDelay: 2 * cancelGracePeriod}
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, connectError("open PostgreSQL query connection", err)
	}
	if schema != "" {
		if _, err := conn.Exec(ctx, setSearchPath, schema); err != nil {
			_ = conn.Close(ctx)
			return nil, pgErr(err)
		}
	}
	return &queryConn{conn: conn, cfg: cfg}, nil
}

// setSearchPath puts the chosen schema first and keeps the default path's
// "$user" and public around it, without naming public twice.
const setSearchPath = `SELECT set_config('search_path',
	'"$user", ' || format('%I', $1::text) || CASE WHEN $1::text = 'public' THEN '' ELSE ', public' END,
	false)`

func (c *queryConn) Broken() bool { return c.conn.IsClosed() }

// Terminate ends the backend of a statement that ignored its cancel request
// (a function catching query_canceled), from a side connection.
func (c *queryConn) Terminate() {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if !c.running {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), cancelGracePeriod)
	defer cancel()
	side, err := pgx.ConnectConfig(ctx, c.cfg)
	if err != nil {
		return
	}
	defer func() { _ = side.Close(ctx) }()
	_, _ = side.Exec(ctx, "SELECT pg_terminate_backend($1)", c.conn.PgConn().PID())
}

func (c *queryConn) setRunning(running bool) {
	c.runMu.Lock()
	c.running = running
	c.runMu.Unlock()
}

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

// Run streams at most limit rows. Past the limit, a statement in the
// connection's own read-only transaction is cancelled server-side: the server
// guarantees it wrote nothing. Any other statement is drained, because a
// function it calls may write and a cancel would undo that.
func (c *queryConn) Run(ctx context.Context, statement string, limit int) (sqldb.StatementResult, error) {
	c.setRunning(true)
	defer c.setRunning(false)
	start := time.Now()
	stmtCtx, stop := context.WithCancel(ctx)
	defer stop()
	res, stopped, err := c.read(stmtCtx, stop, statement, limit, c.ownTx)
	stoppedAtLimit := stopped && ctx.Err() == nil && cancelledByUs(err)
	if err != nil && !stoppedAtLimit {
		if res.Truncated {
			res.ElapsedMS = time.Since(start).Milliseconds()
			return res, pgErr(err)
		}
		return sqldb.StatementResult{}, pgErr(err)
	}
	res.ElapsedMS = time.Since(start).Milliseconds()
	return res, nil
}

// read collects up to limit rows; past it, it calls stop when canStop and
// otherwise drains the remainder.
func (c *queryConn) read(ctx context.Context, stop context.CancelFunc, statement string, limit int, canStop bool) (sqldb.StatementResult, bool, error) {
	sources := c.sourceColumns(ctx, statement)
	rows, err := c.conn.Query(ctx, statement, pgx.QueryExecModeDescribeExec, textResultFormats)
	if err != nil {
		return sqldb.StatementResult{}, false, err
	}
	defer rows.Close()
	out := sqldb.StatementResult{
		Statement:     statement,
		Columns:       fieldNames(rows.FieldDescriptions()),
		SourceColumns: sources,
		ColumnTypes:   columnTypes(c.conn.TypeMap(), rows),
		RowLimit:      limit,
	}
	stopped := false
	var drain *sqldb.Drain
	for rows.Next() {
		if len(out.Rows) >= limit {
			if canStop {
				out.Truncated = true
				stopped = true
				stop()
				break
			}
			if drain == nil {
				out.Truncated = true
				drain = sqldb.StartDrain(ctx, out)
			}
			drain.Row()
			continue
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
