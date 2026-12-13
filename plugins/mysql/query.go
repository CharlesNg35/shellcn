package mysql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func completionRoute(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	database, err := myIdent.Optional(rc.Query().Get("p.database"))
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
	rows, err := queryRows(rc.Ctx, s, `
SELECT TABLE_SCHEMA AS database_name, TABLE_NAME AS relation_name, TABLE_TYPE AS relation_type, COLUMN_NAME AS column_name
FROM information_schema.COLUMNS c
JOIN information_schema.TABLES t USING (TABLE_SCHEMA, TABLE_NAME)
WHERE TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'sys') AND (? = '' OR TABLE_SCHEMA = ?)
ORDER BY TABLE_SCHEMA, TABLE_NAME, ORDINAL_POSITION
LIMIT 2500`, []any{database, database})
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
		database := fmt.Sprint(r["database_name"])
		relation := fmt.Sprint(r["relation_name"])
		kind := "table"
		if fmt.Sprint(r["relation_type"]) == "VIEW" {
			kind = "view"
		}
		add(sqldb.CompletionItem{Label: database, Type: "namespace", Detail: "database"})
		add(sqldb.CompletionItem{Label: relation, Type: kind, Detail: database, Apply: quoteIdent(database) + "." + quoteIdent(relation)})
		column := fmt.Sprint(r["column_name"])
		if column != "" && column != "<nil>" {
			add(sqldb.CompletionItem{Label: column, Type: "property", Detail: database + "." + relation})
		}
	}
	return items, nil
}

var cancelQuery = sqldb.CancelHandler(func(rc *plugin.RequestContext) (*sqldb.RequestRegistry, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	return s.requests, nil
})

func queryStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := mysqlSession(rc)
	if err != nil {
		return err
	}
	database, err := myIdent.Optional(rc.Query().Get("p.database"))
	if err != nil {
		return err
	}
	return sqldb.QueryStream{
		Syntax:         sqldb.MySQLSyntax,
		ReadOnly:       s.opts.ReadOnly,
		RequireConfirm: s.opts.RequireConfirm,
		ConfirmMessage: "This MySQL statement can change data, schema, or privileges. Review it before running.",
		Timeout:        s.opts.QueryTimeout,
		RowLimit:       s.opts.RowLimit,
		RedactPatterns: s.opts.RedactPatterns,
		Requests:       s.requests,
		Locate:         locateError,
		Explainer:      explainer{},
		Open: func(ctx context.Context) (sqldb.QueryConn, error) {
			return s.openQueryConn(ctx, database)
		},
	}.Serve(rc, client)
}

// queryConn is a dedicated connection pinned to one editor tab, so
// transactions, USE and session variables persist between runs and never leak
// into the shared pool.
type queryConn struct {
	db        *sql.DB
	conn      *sql.Conn
	id        int64
	connector driver.Connector
	broken    bool
	// killMu serialises KILL QUERY with the end of a statement, so a kill
	// can never land on the next statement of this connection.
	killMu  sync.Mutex
	running bool
	// The driver does not expose the server's transaction flag and MySQL has
	// no @@in_transaction, so the state follows the statements that ran and
	// the session's autocommit setting.
	inTx       bool
	prepared   bool
	autocommit bool
	// readOnly sessions are the only ones a row-limit KILL QUERY may stop:
	// elsewhere a procedure could have writes left to run.
	readOnly bool
}

func (c *queryConn) InTransaction() bool { return c.inTx }

func (c *queryConn) TransactionPrepared() bool { return c.prepared }

func (s *Session) openQueryConn(ctx context.Context, database string) (*queryConn, error) {
	cfg, err := driverConfig(s.opts, s.net)
	if err != nil {
		return nil, err
	}
	// Cancellation is done with KILL QUERY, which keeps the connection; the
	// driver's own context handling would close it. The read deadline only
	// backs that up if the server cannot be reached.
	cfg.ReadTimeout = s.opts.QueryTimeout + cancelGracePeriod
	if database != "" {
		cfg.DBName = database
	}
	connector, err := mysqldriver.NewConnector(cfg)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid MySQL connection config: %v", plugin.ErrInvalidInput, err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, mysqlErr(err)
	}
	c := &queryConn{db: db, conn: conn, connector: connector, readOnly: s.opts.ReadOnly}
	setup := []string{}
	if s.opts.ReadOnly {
		setup = append(setup, "SET SESSION TRANSACTION READ ONLY")
	}
	for _, stmt := range setup {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			_ = c.Close()
			return nil, mysqlErr(err)
		}
	}
	if err := conn.QueryRowContext(ctx, "SELECT CONNECTION_ID(), @@autocommit").Scan(&c.id, &c.autocommit); err != nil {
		_ = c.Close()
		return nil, mysqlErr(err)
	}
	return c, nil
}

func (c *queryConn) Broken() bool {
	c.killMu.Lock()
	defer c.killMu.Unlock()
	return c.broken
}

func (c *queryConn) Close() error {
	_ = c.conn.Close()
	return c.db.Close()
}

// kill stops the running statement from a short-lived side connection made
// with the same credentials, so it works even after the session's pool closed.
// A broken connection is never killed: its thread id may belong to someone
// else by now.
func (c *queryConn) kill() {
	c.killMu.Lock()
	defer c.killMu.Unlock()
	if !c.running || c.broken {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), cancelGracePeriod)
	defer cancel()
	admin := sql.OpenDB(c.connector)
	defer func() { _ = admin.Close() }()
	_, _ = admin.ExecContext(ctx, "KILL QUERY "+strconv.FormatInt(c.id, 10))
}

func (c *queryConn) setRunning(running bool) {
	c.killMu.Lock()
	c.running = running
	c.killMu.Unlock()
}

// Run always uses the query path: whether a statement returns rows is decided
// by the server's result set, not guessed from its first keyword, so CALL,
// TABLE and parenthesised SELECTs show their rows.
func (c *queryConn) Run(ctx context.Context, statement string, limit int) (sqldb.StatementResult, error) {
	start := time.Now()
	done := make(chan struct{})
	killed := make(chan struct{})
	var once sync.Once
	stop := func() {
		once.Do(func() {
			c.kill()
			close(killed)
		})
	}
	go func() {
		select {
		case <-ctx.Done():
			stop()
		case <-done:
		}
	}()
	c.setRunning(true)
	defer close(done)
	defer c.setRunning(false)
	rows, err := c.conn.QueryContext(context.WithoutCancel(ctx), statement)
	if err != nil {
		c.trackFailure(err)
		return sqldb.StatementResult{}, c.fail(err)
	}
	out := sqldb.StatementResult{Statement: statement, RowLimit: limit}
	columns, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return sqldb.StatementResult{}, c.fail(err)
	}
	out.Columns = columns
	out.ColumnTypes = databaseTypes(rows)
	limitStop := false
	var drain *sqldb.Drain
	for rows.Next() {
		if len(out.Rows) >= limit {
			out.Truncated = true
			if c.readOnly {
				limitStop = true
				stop()
				break
			}
			if drain == nil {
				drain = sqldb.StartDrain(ctx, out)
			}
			drain.Row()
			continue
		}
		values, err := scanTypedValues(rows, columns, out.ColumnTypes)
		if err != nil {
			_ = rows.Close()
			return sqldb.StatementResult{}, c.fail(err)
		}
		out.Rows = append(out.Rows, values)
	}
	closeErr := rows.Close()
	if err := errors.Join(rows.Err(), closeErr); err != nil {
		stoppedAtLimit := limitStop && ctx.Err() == nil && queryInterrupted(err)
		if !stoppedAtLimit {
			c.trackFailure(err)
			return kept(out, start), c.fail(err)
		}
	}
	if ctx.Err() != nil {
		// A killed SLEEP() or a partially read result still ends without an
		// error; the statement was stopped, so report that.
		return kept(out, start), ctx.Err()
	}
	if len(columns) == 0 {
		var affected int64
		if err := c.conn.QueryRowContext(ctx, "SELECT ROW_COUNT()").Scan(&affected); err == nil && affected >= 0 {
			out.RowCount = affected
			out.CommandTag = sqldb.FirstKeyword(statement) + " " + strconv.FormatInt(affected, 10)
		} else {
			out.CommandTag = sqldb.FirstKeyword(statement)
		}
	} else {
		out.RowCount = int64(len(out.Rows))
	}
	out.ElapsedMS = time.Since(start).Milliseconds()
	c.trackSuccess(ctx, statement)
	return out, nil
}

// trackSuccess follows the transaction state after a statement. With
// autocommit off every statement but a commit or rollback leaves a
// transaction open, and switching autocommit back on commits it.
func (c *queryConn) trackSuccess(ctx context.Context, statement string) {
	switch sqldb.TransactionEffect(sqldb.MySQLSyntax, statement) {
	case sqldb.TxBegins:
		c.inTx, c.prepared = true, false
	case sqldb.TxEnds:
		c.inTx, c.prepared = false, false
	case sqldb.TxPrepares:
		c.inTx, c.prepared = true, true
	default:
		if !c.autocommit {
			c.inTx = true
		}
	}
	if sqldb.FirstKeyword(statement) != "SET" {
		return
	}
	was := c.autocommit
	if err := c.conn.QueryRowContext(ctx, "SELECT @@autocommit").Scan(&c.autocommit); err != nil {
		return
	}
	if c.autocommit && !was && !c.prepared {
		c.inTx = false
	}
}

// trackFailure clears the transaction a deadlock rolled back.
func (c *queryConn) trackFailure(err error) {
	var me *mysqldriver.MySQLError
	if errors.As(err, &me) && me.Number == 1213 {
		c.inTx, c.prepared = false, false
	}
}

func (c *queryConn) fail(err error) error {
	if errors.Is(err, driver.ErrBadConn) || errors.Is(err, mysqldriver.ErrInvalidConn) {
		c.killMu.Lock()
		c.broken = true
		c.killMu.Unlock()
	}
	return mysqlErr(err)
}

// queryInterrupted matches the error MySQL returns for a KILL QUERY.
func queryInterrupted(err error) bool {
	var me *mysqldriver.MySQLError
	return errors.As(err, &me) && me.Number == 1317
}

// kept returns the rows read before a statement past the row limit was
// stopped, so they can still be shown; any other failed statement has none.
func kept(out sqldb.StatementResult, start time.Time) sqldb.StatementResult {
	if !out.Truncated {
		return sqldb.StatementResult{}
	}
	out.RowCount = int64(len(out.Rows))
	out.ElapsedMS = time.Since(start).Milliseconds()
	return out
}
