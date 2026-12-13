package mysql

import (
	"context"
	"fmt"
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func tableRows(rc *plugin.RequestContext) (any, error) {
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	limit := sqldb.PageLimit(req.Limit, s.opts.RowLimit)
	offset, err := plugin.OffsetCursor(req.Cursor)
	if err != nil {
		return nil, err
	}
	var cols []string
	if sqldb.NeedsViewColumns(req) {
		cols, err = columnNames(rc.Ctx, s, database, table)
		if err != nil {
			return nil, err
		}
	}
	where, args, err := rowsWhere(req, cols, s.opts.RedactPatterns)
	if err != nil {
		return nil, err
	}
	// COUNT(*) is a full index scan on InnoDB — and casts every column of every row
	// when the search clause is set — so the total is only computed on request.
	var total *int
	if sqldb.ExactCountRequested(req) {
		var n int
		if err := s.db.QueryRowContext(rc.Ctx, "SELECT COUNT(*) FROM "+qualified(database, table)+where, args...).Scan(&n); err != nil {
			return nil, mysqlErr(err)
		}
		total = &n
	}
	pk, err := primaryKeyColumns(rc.Ctx, s, database, table)
	if err != nil {
		return nil, err
	}
	orderBy, err := dialect.OrderBy(req.Sort, sqldb.TieBreak(pk, s.opts.RedactPatterns))
	if err != nil {
		return nil, err
	}
	dataArgs := append(args, sqldb.OverFetch(limit), offset)
	fetched, err := queryRows(rc.Ctx, s, fmt.Sprintf("SELECT * FROM %s%s%s LIMIT ? OFFSET ?", qualified(database, table), where, orderBy), dataArgs)
	if err != nil {
		return nil, err
	}
	rows, more := sqldb.TrimOverFetch(fetched, limit)
	attachRowKeys(rows, pk, s.opts.RedactPatterns)
	fks, err := foreignKeys(rc.Ctx, s, database, table)
	if err != nil {
		return nil, err
	}
	attachForeignKeys(rows, fks)
	redactRows(rows, s.opts.RedactPatterns)
	return sqldb.OffsetPage(rows, offset, more, total), nil
}

// rowsWhere is the grid page's WHERE clause and its bound args. Sort and filter
// fields must be real, non-redacted columns of cols, and the free-text search
// reads only the non-redacted ones.
func rowsWhere(req plugin.PageRequest, cols, patterns []string) (string, []any, error) {
	if err := sqldb.CheckViewColumns(req, cols, patterns); err != nil {
		return "", nil, err
	}
	searchClause, searchArgs := dialect.SearchClause("CHAR", sqldb.SearchableColumns(cols, patterns), req.Search(), 1)
	colWhere, colArgs, _, err := dialect.WhereClause("CHAR", req.Where, 1)
	if err != nil {
		return "", nil, err
	}
	conds := []string{}
	for _, c := range []string{searchClause, colWhere} {
		if c != "" {
			conds = append(conds, c)
		}
	}
	args := append(append([]any{}, searchArgs...), colArgs...)
	if len(conds) == 0 {
		return "", args, nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args, nil
}

// foreignKeys maps each FK column to the referenced table's ref, attached under
// the row's plugin.RowLinks entry, which the grid renders as links.
func foreignKeys(ctx context.Context, s *Session, database, table string) (map[string]plugin.ResourceIdentity, error) {
	rows, err := queryRows(ctx, s, `
SELECT COLUMN_NAME AS col, REFERENCED_TABLE_SCHEMA AS ref_schema, REFERENCED_TABLE_NAME AS ref_table
FROM information_schema.KEY_COLUMN_USAGE
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND REFERENCED_TABLE_NAME IS NOT NULL`, []any{database, table})
	if err != nil {
		return nil, err
	}
	out := map[string]plugin.ResourceIdentity{}
	for _, r := range rows {
		col, refSchema, refTable := fmt.Sprint(r["col"]), fmt.Sprint(r["ref_schema"]), fmt.Sprint(r["ref_table"])
		out[col] = plugin.ResourceIdentity{Kind: "table", Namespace: refSchema, Name: refTable, UID: refSchema + "." + refTable}
	}
	return out, nil
}

func attachForeignKeys(rows []plugin.TableRow, fks map[string]plugin.ResourceIdentity) {
	if len(fks) == 0 {
		return
	}
	for _, r := range rows {
		r[plugin.RowLinks] = fks
	}
}

func insertRow(rc *plugin.RequestContext) (any, error) {
	s, table, m, err := rowMutationInput(rc)
	if err != nil {
		return nil, err
	}
	stmt, args, err := dialect.Insert(table, m.Values)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, stmt, args...); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func updateRow(rc *plugin.RequestContext) (any, error) {
	return keyedRowMutation(rc, false)
}

func deleteRow(rc *plugin.RequestContext) (any, error) {
	return keyedRowMutation(rc, true)
}

func rowMutationInput(rc *plugin.RequestContext) (*Session, string, sqldb.RowMutation, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, "", sqldb.RowMutation{}, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, "", sqldb.RowMutation{}, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, "", sqldb.RowMutation{}, err
	}
	var m sqldb.RowMutation
	if err := rc.Bind(&m); err != nil {
		return nil, "", sqldb.RowMutation{}, err
	}
	return s, qualified(database, table), m, nil
}

// keyedRowMutation runs an UPDATE or DELETE, but only after confirming the
// client's key is exactly the table's primary key and that it affects one row.
func keyedRowMutation(rc *plugin.RequestContext, del bool) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var m sqldb.RowMutation
	if err := rc.Bind(&m); err != nil {
		return nil, err
	}
	pk, err := primaryKeyColumns(rc.Ctx, s, database, table)
	if err != nil {
		return nil, err
	}
	if err := sqldb.ValidateRowKey(pk, m.Key); err != nil {
		return nil, err
	}
	qual := qualified(database, table)
	var stmt string
	var args []any
	if del {
		stmt, args, err = dialect.Delete(qual, m.Key)
	} else {
		stmt, args, err = dialect.Update(qual, m.Key, m.Values)
	}
	if err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(rc.Ctx, stmt, args...)
	if err != nil {
		return nil, mysqlErr(err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, fmt.Errorf("%w: row no longer matches (it may have changed)", plugin.ErrNotFound)
	}
	return actionResult{OK: true}, nil
}

// columnNames returns a table's column names in order, for building the data
// grid's search, sort and column filters.
func columnNames(ctx context.Context, s *Session, database, table string) ([]string, error) {
	rows, err := queryRows(ctx, s, `
SELECT COLUMN_NAME AS name
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY ORDINAL_POSITION`, []any{database, table})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprint(r["name"]))
	}
	return out, nil
}

func primaryKeyColumns(ctx context.Context, s *Session, database, table string) ([]string, error) {
	rows, err := queryRows(ctx, s, `
SELECT COLUMN_NAME AS name
FROM information_schema.KEY_COLUMN_USAGE
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND CONSTRAINT_NAME = 'PRIMARY'
ORDER BY ORDINAL_POSITION`, []any{database, table})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprint(r["name"]))
	}
	return out, nil
}

// attachRowKeys tags each row with the primary-key map the editable grid echoes
// back for UPDATE/DELETE. The grid stays read-only when the table has no primary
// key or when a key column is itself sensitive (so a redacted value is never
// shipped raw inside _key).
func attachRowKeys(rows []plugin.TableRow, pk, patterns []string) {
	if len(pk) == 0 || sqldb.AnyColumnRedacted(pk, patterns) {
		return
	}
	for _, r := range rows {
		key := map[string]any{}
		for _, col := range pk {
			key[col] = r[col]
		}
		r[plugin.RowKey] = key
	}
}
