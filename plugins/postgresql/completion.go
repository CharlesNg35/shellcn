package postgresql

import (
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const completionRelationsSQL = `
SELECT n.nspname AS schema, c.relname AS name, c.relkind::text AS kind, obj_description(c.oid, 'pg_class') AS comment
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r','p','v','m','f') AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
ORDER BY n.nspname, c.relname`

const completionColumnsSelect = `
SELECT n.nspname AS schema, c.relname AS relation, a.attname AS name,
       format_type(a.atttypid, a.atttypmod) AS type,
       a.attnotnull AS not_null,
       EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.oid AND i.indisprimary AND a.attnum = ANY (i.indkey)) AS primary_key
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE a.attnum > 0 AND NOT a.attisdropped
  AND c.relkind IN ('r','p','v','m','f') AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'`

// completionColumnsSQL puts the picked schema's tables first, so a catalog cut
// at the column cap keeps the ones most likely typed.
const completionColumnsSQL = completionColumnsSelect + `
ORDER BY (n.nspname = $2) DESC, n.nspname, c.relname, a.attnum
LIMIT $1`

const tableColumnsCompletionSQL = completionColumnsSelect + `
  AND n.nspname = $1 AND c.relname = $2
ORDER BY a.attnum
LIMIT $3`

// completionFunctionsSQL lists user functions and the documented built-ins,
// leaving out type I/O, operator implementations and planner support.
const completionFunctionsSQL = `
SELECT p.proname AS name, pg_get_function_arguments(p.oid) AS args, pg_get_function_result(p.oid) AS result, d.description AS comment
FROM pg_proc p
JOIN pg_namespace n ON n.oid = p.pronamespace
LEFT JOIN pg_description d ON d.objoid = p.oid AND d.classoid = 'pg_proc'::regclass AND d.objsubid = 0
WHERE p.prokind IN ('f','a','w')
  AND n.nspname <> 'information_schema'
  AND p.proname !~ '^_'
  AND (n.nspname <> 'pg_catalog' OR (d.description IS NOT NULL
       AND d.description NOT LIKE 'implementation of%' AND d.description NOT LIKE 'I/O%'
       AND d.description NOT LIKE '%(internal)%' AND d.description NOT LIKE '%support%'
       AND d.description NOT LIKE '%selectivity%' AND d.description NOT LIKE 'convert%'))
  AND pg_get_function_arguments(p.oid) !~ 'internal'
  AND pg_get_function_result(p.oid) NOT IN ('internal','trigger','event_trigger','fdw_handler','index_am_handler','table_am_handler','language_handler','tsm_handler')
ORDER BY p.proname, p.pronargs`

var completionKeywords = []string{"ORDER BY", "GROUP BY", "PARTITION BY", "LEFT JOIN", "INNER JOIN", "ON CONFLICT", "CREATE TABLE", "ALTER TABLE", "INSERT INTO", "DELETE FROM", "RETURNING"}

// completionRoute serves the console's catalog for the picked database:
// every table and view, their typed columns, and functions with signatures.
// Unqualified names resolve in the picked schema, else the search path's.
// With the relation param it serves that one table's columns.
func completionRoute(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if relation := rc.ParamOrQuery(plugin.CompletionRelationParam); relation != "" {
		return tableColumnsCompletion(rc, s, pool, relation)
	}
	schema, err := pgIdent.Optional(rc.ParamOrQuery("schema"))
	if err != nil {
		return nil, err
	}
	if schema == "" {
		rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `SELECT current_schema() AS schema`, nil)
		if err != nil {
			return nil, err
		}
		if len(rows) == 1 && rows[0]["schema"] != nil {
			schema = fmt.Sprint(rows[0]["schema"])
		}
	}
	cat := sqldb.NewCatalog(schema)
	cat.Keywords(completionKeywords...)
	relations, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, completionRelationsSQL, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range relations {
		ns := fmt.Sprint(r["schema"])
		kind := fmt.Sprint(r["kind"])
		cat.Namespace(ns, "schema")
		cat.Table(ns, fmt.Sprint(r["name"]), kind == "v" || kind == "m", text(r["comment"]))
	}
	columns, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, completionColumnsSQL, []any{sqldb.CatalogColumnCap + 1, schema})
	if err != nil {
		return nil, err
	}
	addColumns(cat, columns)
	functions, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, completionFunctionsSQL, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range functions {
		cat.Function(fmt.Sprint(r["name"]), sqldb.SplitParams(text(r["args"])), text(r["result"]), text(r["comment"]))
	}
	return cat.Result(), nil
}

func tableColumnsCompletion(rc *plugin.RequestContext, s *Session, pool *pgxpool.Pool, relation string) (any, error) {
	schema, table, ok := sqldb.SplitRelation(relation)
	if !ok {
		return nil, fmt.Errorf("%w: relation must be schema.table", plugin.ErrInvalidInput)
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, tableColumnsCompletionSQL, []any{schema, table, sqldb.CatalogColumnCap})
	if err != nil {
		return nil, err
	}
	cat := sqldb.NewCatalog(schema)
	addColumns(cat, rows)
	return cat.Result(), nil
}

func addColumns(cat *sqldb.Catalog, rows []plugin.TableRow) {
	for _, r := range rows {
		var notes []string
		if truthy(r["primary_key"]) {
			notes = append(notes, "primary key")
		} else if truthy(r["not_null"]) {
			notes = append(notes, "not null")
		}
		cat.Column(fmt.Sprint(r["schema"]), fmt.Sprint(r["relation"]), fmt.Sprint(r["name"]), fmt.Sprint(r["type"]), notes...)
	}
}

func text(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func truthy(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return b == "t" || b == "true"
	}
	return false
}
