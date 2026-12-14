package postgresql

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func tableRows(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	limit := sqldb.PageLimit(req.Limit, s.opts.RowLimit)
	offset, err := plugin.OffsetCursor(req.Cursor)
	if err != nil {
		return nil, err
	}
	var cols []string
	d := dialect
	if sqldb.NeedsViewColumns(req) {
		var docs sqldb.JSONColumns
		var nullable map[string]bool
		if cols, docs, nullable, err = relationColumns(rc.Ctx, pool, s.opts.QueryTimeout, schema, table); err != nil {
			return nil, err
		}
		d = dialect.WithJSON(docs).WithNullable(nullable)
	}
	qualified := sqldb.Qualified(schema, table)
	where, args, next, err := rowsWhere(d, req, cols, s.opts.MaskedColumns)
	if err != nil {
		return nil, err
	}
	// COUNT(*) is a full sequential scan in PostgreSQL, so the total is only
	// computed on request; otherwise an over-fetched row answers "is there more".
	var total *int
	if sqldb.ExactCountRequested(req) {
		var n int
		if err := pool.QueryRow(rc.Ctx, "SELECT COUNT(*) FROM "+qualified+where, args...).Scan(&n); err != nil {
			return nil, pgErr(err)
		}
		total = &n
	}
	pk, err := primaryKeyColumns(rc.Ctx, pool, s.opts.QueryTimeout, schema, table)
	if err != nil {
		return nil, err
	}
	orderBy, err := d.OrderBy(req.Sort, sqldb.TieBreak(pk, s.opts.MaskedColumns))
	if err != nil {
		return nil, err
	}
	dataArgs := append(args, sqldb.OverFetch(limit), offset)
	sqlText := "SELECT * FROM " + qualified + where + orderBy +
		" LIMIT " + sqldb.DollarPlaceholder(next) + " OFFSET " + sqldb.DollarPlaceholder(next+1)
	fetched, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, sqlText, dataArgs)
	if err != nil {
		return nil, err
	}
	rows, more := sqldb.TrimOverFetch(fetched, limit)
	attachRowKeys(rows, pk, s.opts.MaskedColumns)
	fks, err := foreignKeys(rc.Ctx, pool, s.opts.QueryTimeout, rc.ParamOrQuery("database"), schema, table)
	if err != nil {
		return nil, err
	}
	attachForeignKeys(rows, fks)
	s.opts.MaskedColumns.MaskRecords(rows)
	return sqldb.OffsetPage(rows, offset, more, total), nil
}

// rowsWhere is the grid page's WHERE clause and its bound args, numbered from
// $1; next is the first free placeholder. Sort and filter fields must be real,
// non-redacted columns of cols, and the free-text search reads only the
// non-redacted ones.
func rowsWhere(d sqldb.Dialect, req plugin.PageRequest, cols []string, mask plugin.ColumnMask) (where string, args []any, next int, err error) {
	if err := sqldb.CheckViewColumns(req, cols, mask); err != nil {
		return "", nil, 0, err
	}
	conds := []string{}
	search, args := d.SearchClause("TEXT", sqldb.SearchableColumns(cols, mask), req.Search(), 1)
	if search != "" {
		conds = append(conds, search)
	}
	colWhere, colArgs, next, err := d.WhereClause("TEXT", req.Where, len(args)+1)
	if err != nil {
		return "", nil, 0, err
	}
	if colWhere != "" {
		conds = append(conds, colWhere)
		args = append(args, colArgs...)
	}
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	return where, args, next, nil
}

// foreignKeys maps each FK column of a table to the ResourceIdentity of the table it
// references, so the grid can turn those cells into navigation links.
func foreignKeys(ctx context.Context, pool *pgxpool.Pool, timeout time.Duration, database, schema, table string) (map[string]plugin.ResourceIdentity, error) {
	rows, err := queryRows(ctx, pool, timeout, `
SELECT kcu.column_name AS col, ccu.table_schema AS ref_schema, ccu.table_name AS ref_table
FROM information_schema.table_constraints tc
JOIN information_schema.key_column_usage kcu
  ON kcu.constraint_name = tc.constraint_name AND kcu.constraint_schema = tc.constraint_schema
JOIN information_schema.constraint_column_usage ccu
  ON ccu.constraint_name = tc.constraint_name AND ccu.constraint_schema = tc.constraint_schema
WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_schema = $1 AND tc.table_name = $2`, []any{schema, table})
	if err != nil {
		return nil, err
	}
	out := map[string]plugin.ResourceIdentity{}
	for _, r := range rows {
		col, refSchema, refTable := fmt.Sprint(r["col"]), fmt.Sprint(r["ref_schema"]), fmt.Sprint(r["ref_table"])
		out[col] = plugin.ResourceIdentity{Kind: "table", Scope: database, Namespace: refSchema, Name: refTable, UID: database + "." + refSchema + "." + refTable}
	}
	return out, nil
}

// attachForeignKeys tags rows with the table-level link map (column -> referenced
// table ref) under plugin.RowLinks, which the grid renders as links.
func attachForeignKeys(rows []plugin.TableRow, fks map[string]plugin.ResourceIdentity) {
	if len(fks) == 0 {
		return
	}
	for _, r := range rows {
		r[plugin.RowLinks] = fks
	}
}

// attachRowKeys tags each row with the primary-key/value map the editable grid
// echoes back for UPDATE/DELETE. The grid stays read-only when the table has no
// primary key, or when a key column is itself sensitive (so a redacted value is
// never shipped raw inside _key).
func attachRowKeys(rows []plugin.TableRow, pk []string, mask plugin.ColumnMask) {
	if len(pk) == 0 || mask.MasksAny(pk) {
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

// relationColumns returns a table's or view's column names in order: the only
// fields a grid page may sort, filter or search on.
func relationColumns(ctx context.Context, pool *pgxpool.Pool, timeout time.Duration, schema, table string) ([]string, sqldb.JSONColumns, map[string]bool, error) {
	rows, err := queryRows(ctx, pool, timeout, `
SELECT a.attname AS name, NOT a.attnotnull AS nullable,
  COALESCE(NULLIF(t.typbasetype, 0), t.oid) IN ('json'::regtype, 'jsonb'::regtype) AS doc
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_type t ON t.oid = a.atttypid
WHERE n.nspname = $1 AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`, []any{schema, table})
	if err != nil {
		return nil, nil, nil, err
	}
	out := make([]string, 0, len(rows))
	docs := sqldb.JSONColumns{}
	nullable := map[string]bool{}
	for _, r := range rows {
		name := fmt.Sprint(r["name"])
		out = append(out, name)
		if r["doc"] == true {
			docs[name] = true
		}
		if r["nullable"] == true {
			nullable[name] = true
		}
	}
	return out, docs, nullable, nil
}

// tableDialect is the dialect for writing rows of one table, knowing its
// JSON document columns.
func tableDialect(rc *plugin.RequestContext, pool *pgxpool.Pool, s *Session, schema, table string) (sqldb.Dialect, error) {
	_, docs, _, err := relationColumns(rc.Ctx, pool, s.opts.QueryTimeout, schema, table)
	if err != nil {
		return dialect, err
	}
	return dialect.WithJSON(docs), nil
}

func primaryKeyColumns(ctx context.Context, pool *pgxpool.Pool, timeout time.Duration, schema, table string) ([]string, error) {
	rows, err := queryRows(ctx, pool, timeout, `
SELECT a.attname AS name
FROM pg_index i
JOIN pg_class c ON c.oid = i.indrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
WHERE i.indisprimary AND n.nspname = $1 AND c.relname = $2
ORDER BY array_position(i.indkey, a.attnum)`, []any{schema, table})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprint(r["name"]))
	}
	return out, nil
}

func insertRow(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var m sqldb.RowMutation
	if err := rc.Bind(&m); err != nil {
		return nil, err
	}
	d, err := tableDialect(rc, pool, s, schema, table)
	if err != nil {
		return nil, err
	}
	stmt, args, err := d.Insert(sqldb.Qualified(schema, table), m.Values)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, stmt, args...); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func updateRow(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var m sqldb.RowMutation
	if err := rc.Bind(&m); err != nil {
		return nil, err
	}
	if err := validateRowKey(rc, pool, s, schema, table, m.Key); err != nil {
		return nil, err
	}
	d, err := tableDialect(rc, pool, s, schema, table)
	if err != nil {
		return nil, err
	}
	stmt, args, err := d.Update(sqldb.Qualified(schema, table), m.Key, m.Values)
	if err != nil {
		return nil, err
	}
	tag, err := pool.Exec(rc.Ctx, stmt, args...)
	if err != nil {
		return nil, pgErr(err)
	}
	return singleRowResult(tag.RowsAffected())
}

func deleteRow(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var m sqldb.RowMutation
	if err := rc.Bind(&m); err != nil {
		return nil, err
	}
	if err := validateRowKey(rc, pool, s, schema, table, m.Key); err != nil {
		return nil, err
	}
	d, err := tableDialect(rc, pool, s, schema, table)
	if err != nil {
		return nil, err
	}
	stmt, args, err := d.Delete(sqldb.Qualified(schema, table), m.Key)
	if err != nil {
		return nil, err
	}
	tag, err := pool.Exec(rc.Ctx, stmt, args...)
	if err != nil {
		return nil, pgErr(err)
	}
	return singleRowResult(tag.RowsAffected())
}

// validateRowKey loads the table's primary key and rejects any client key that
// is not exactly that key, so a mutation can only ever target one row.
func validateRowKey(rc *plugin.RequestContext, pool *pgxpool.Pool, s *Session, schema, table string, key map[string]any) error {
	pk, err := primaryKeyColumns(rc.Ctx, pool, s.opts.QueryTimeout, schema, table)
	if err != nil {
		return err
	}
	return sqldb.ValidateRowKey(pk, key)
}

func singleRowResult(affected int64) (any, error) {
	if affected == 0 {
		return nil, fmt.Errorf("%w: row no longer matches (it may have changed)", plugin.ErrNotFound)
	}
	return actionResult{OK: true}, nil
}
