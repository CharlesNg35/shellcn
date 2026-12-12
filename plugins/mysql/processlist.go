package mysql

import (
	"context"
	"database/sql"
	"errors"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	errSpecificAccessDenied = 1227
	errTableAccessDenied    = 1142
	errUnknownTable         = 1109
	errNoSuchTable          = 1146
	errNotThreadOwner       = 1095
	errDBAccessDenied       = 1044
	errColumnAccessDenied   = 1143

	// trxNeedsProcess fills the transaction column when INNODB_TRX is not
	// readable, so an empty cell is never mistaken for "no transaction".
	trxNeedsProcess = "needs PROCESS privilege"
)

// deniedByServer reports MySQL error codes that mean the account lacks a
// privilege, which the API reports as forbidden with the server's reason.
func deniedByServer(code uint16) bool {
	switch code {
	case errTableAccessDenied, errSpecificAccessDenied, errNotThreadOwner, errDBAccessDenied, errColumnAccessDenied:
		return true
	}
	return false
}

func mysqlCode(err error) uint16 {
	var me *mysqldriver.MySQLError
	if errors.As(err, &me) {
		return me.Number
	}
	return 0
}

func missingTable(err error) bool {
	code := mysqlCode(err)
	return code == errNoSuchTable || code == errUnknownTable
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// rawRows is queryRows without error mapping, so callers can branch on the
// server's error code before it becomes an API error.
func rawRows(ctx context.Context, q querier, sqlText string, args []any) ([]plugin.TableRow, error) {
	rows, err := q.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []plugin.TableRow{}
	for rows.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		values = sqldb.DisplayValues(columns, values)
		r := plugin.TableRow{}
		for i, name := range columns {
			r[name] = values[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// processTables lists the processlist sources to try: performance_schema's
// (MySQL 8.0.22+, no global mutex) when the schema is enabled, then the
// deprecated information_schema table that MariaDB and older servers need.
func processTables(ctx context.Context, q querier) []string {
	tables := []string{"information_schema.PROCESSLIST"}
	rows, err := rawRows(ctx, q, `SELECT @@performance_schema AS enabled`, nil)
	if err == nil && len(rows) == 1 && truthy(rows[0]["enabled"]) {
		tables = append([]string{"performance_schema.processlist"}, tables...)
	}
	return tables
}

func processQuery(table string, withTrx bool, where string) string {
	trx := `NULL AS trx_state, NULL AS trx_seconds, NULL AS trx_rows_locked, NULL AS trx_rows_modified`
	join := ""
	if withTrx {
		trx = `t.trx_state, TIMESTAMPDIFF(SECOND, t.trx_started, NOW()) AS trx_seconds, t.trx_rows_locked, t.trx_rows_modified`
		join = `
LEFT JOIN information_schema.INNODB_TRX t ON t.trx_mysql_thread_id = p.ID`
	}
	return `
SELECT p.ID AS id, p.USER AS ` + "`user`" + `, p.HOST AS host, p.DB AS db, p.COMMAND AS command,
       p.TIME AS seconds, p.STATE AS state, p.INFO AS query, ` + trx + `,
       p.ID = CONNECTION_ID() AS own
FROM ` + table + ` p` + join + where
}

// queryProcesses reads the processlist from the best available source. MySQL
// lets every account see its own threads, but INNODB_TRX needs PROCESS, so
// without it the rows come back with the transaction columns marked instead
// of failing the whole view.
func queryProcesses(ctx context.Context, q querier, where, order string, args []any) ([]plugin.TableRow, error) {
	var firstErr error
	for _, table := range processTables(ctx, q) {
		for _, withTrx := range []bool{true, false} {
			rows, err := rawRows(ctx, q, processQuery(table, withTrx, where)+order, args)
			if err == nil {
				if !withTrx {
					for _, r := range rows {
						r["trx_state"] = trxNeedsProcess
					}
				}
				return rows, nil
			}
			if firstErr == nil {
				firstErr = err
			}
			if withTrx && mysqlCode(err) == errSpecificAccessDenied {
				continue
			}
			if missingTable(err) || mysqlCode(err) == errTableAccessDenied {
				break
			}
			return nil, mysqlErr(err)
		}
	}
	return nil, mysqlErr(firstErr)
}
