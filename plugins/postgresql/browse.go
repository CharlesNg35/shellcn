package postgresql

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func treeDatabases(rc *plugin.RequestContext) (any, error) {
	res, err := listDatabases(rc)
	if err != nil {
		return nil, err
	}
	page := res.(plugin.Page[plugin.TableRow])
	nodes := make([]plugin.TreeNode, 0, len(page.Items))
	for _, r := range page.Items {
		name := fmt.Sprint(r["name"])
		nodes = append(nodes, plugin.TreeNode{
			Key:            "db:" + name,
			Label:          name,
			Icon:           icon("database"),
			Ref:            &plugin.ResourceIdentity{Kind: "database", Name: name, UID: name},
			ChildrenSource: &plugin.DataSource{RouteID: "postgresql.tree.schemas", Params: map[string]string{"database": name}},
		})
	}
	return plugin.Page[plugin.TreeNode]{Items: nodes, NextCursor: page.NextCursor, Total: page.Total}, nil
}

func treeSchemas(rc *plugin.RequestContext) (any, error) {
	database := paramOf(rc, "database")
	res, err := listSchemas(rc)
	if err != nil {
		return nil, err
	}
	page := res.(plugin.Page[plugin.TableRow])
	nodes := make([]plugin.TreeNode, 0, len(page.Items))
	for _, r := range page.Items {
		name := fmt.Sprint(r["name"])
		nodes = append(nodes, plugin.TreeNode{
			Key:            "db:" + database + ":schema:" + name,
			Label:          name,
			Icon:           icon("folder-tree"),
			Ref:            &plugin.ResourceIdentity{Kind: "schema", Scope: database, Name: name, UID: database + "." + name},
			ChildrenSource: &plugin.DataSource{RouteID: "postgresql.tree.relations", Params: map[string]string{"database": database, "schema": name}},
		})
	}
	return plugin.Page[plugin.TreeNode]{Items: nodes, NextCursor: page.NextCursor, Total: page.Total}, nil
}

func treeRelations(rc *plugin.RequestContext) (any, error) {
	database := paramOf(rc, "database")
	schema := paramOf(rc, "schema")
	_, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT c.relname AS name, c.relkind::text AS kind
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind IN ('r','p','v','m')
ORDER BY c.relname`, []any{schema})
	if err != nil {
		return nil, err
	}
	nodes := make([]plugin.TreeNode, 0, len(rows))
	for _, r := range rows {
		name := fmt.Sprint(r["name"])
		kind, iconName := "table", "table-2"
		if k := fmt.Sprint(r["kind"]); k == "v" || k == "m" {
			kind, iconName = "view", "panel-top"
		}
		nodes = append(nodes, plugin.TreeNode{
			Key:   "db:" + database + ":rel:" + schema + "." + name,
			Label: name,
			Icon:  icon(iconName),
			Ref:   &plugin.ResourceIdentity{Kind: kind, Scope: database, Namespace: schema, Name: name, UID: database + "." + schema + "." + name},
			Leaf:  true,
		})
	}
	total := len(nodes)
	return plugin.Page[plugin.TreeNode]{Items: nodes, Total: &total}, nil
}

func listDatabases(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT d.datname AS name, pg_get_userbyid(d.datdba) AS owner, pg_database_size(d.datname) AS size,
       pg_encoding_to_char(d.encoding) AS encoding
FROM pg_database d
WHERE d.datallowconn AND NOT d.datistemplate
ORDER BY d.datname`, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name := fmt.Sprint(r["name"])
		r["ref"] = plugin.ResourceIdentity{Kind: "database", Name: name, UID: name}
	}
	return pageRows(rc, rows)
}

func databaseOverview(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT current_database() AS name, current_user AS "user", version() AS version,
       pg_database_size(current_database()) AS size,
       (SELECT COUNT(*) FROM pg_namespace WHERE nspname !~ '^pg_' AND nspname <> 'information_schema') AS schemas,
       (SELECT COUNT(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.relkind IN ('r','p') AND n.nspname !~ '^pg_') AS tables`, nil)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.ErrNotFound
	}
	return rows[0], nil
}

func listSchemas(rc *plugin.RequestContext) (any, error) {
	database := paramOf(rc, "database")
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT n.nspname AS name, pg_get_userbyid(n.nspowner) AS owner,
       COUNT(c.oid) FILTER (WHERE c.relkind IN ('r','p')) AS tables,
       COUNT(c.oid) FILTER (WHERE c.relkind = 'v') AS views,
       (SELECT COUNT(*) FROM pg_proc p WHERE p.pronamespace = n.oid) AS functions
FROM pg_namespace n
LEFT JOIN pg_class c ON c.relnamespace = n.oid
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
GROUP BY n.oid, n.nspname, n.nspowner
ORDER BY n.nspname`, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name := fmt.Sprint(r["name"])
		r["ref"] = plugin.ResourceIdentity{Kind: "schema", Scope: database, Name: name, UID: database + "." + name}
	}
	return pageRows(rc, rows)
}

func schemaOverview(rc *plugin.RequestContext) (any, error) {
	schema, err := sqldb.SafeIdentifier(paramOf(rc, "schema"))
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT n.nspname AS name, pg_get_userbyid(n.nspowner) AS owner,
       COUNT(c.oid) FILTER (WHERE c.relkind IN ('r','p')) AS tables,
       COUNT(c.oid) FILTER (WHERE c.relkind = 'v') AS views,
       COUNT(c.oid) FILTER (WHERE c.relkind = 'S') AS sequences,
       (SELECT COUNT(*) FROM pg_proc p WHERE p.pronamespace = n.oid) AS functions
FROM pg_namespace n
LEFT JOIN pg_class c ON c.relnamespace = n.oid
WHERE n.nspname = $1
GROUP BY n.oid, n.nspname, n.nspowner`, []any{schema})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.ErrNotFound
	}
	return rows[0], nil
}

func listTables(rc *plugin.RequestContext) (any, error) {
	return relationList(rc, []string{"r", "p"}, "table")
}

func relationGraph(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	schema, err := sqldb.OptionalIdentifier(paramOf(rc, "schema"))
	if err != nil {
		return nil, err
	}
	colRows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, relationColumnsSQL, []any{schema})
	if err != nil {
		return nil, err
	}
	fkRows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, relationGraphSQL, []any{schema})
	if err != nil {
		return nil, err
	}
	columns := make([]sqldb.TableColumn, 0, len(colRows))
	for _, r := range colRows {
		columns = append(columns, sqldb.TableColumnFromRow(r))
	}
	fks := make([]sqldb.ForeignKey, 0, len(fkRows))
	for _, r := range fkRows {
		fks = append(fks, sqldb.ForeignKeyFromRow(r))
	}
	return sqldb.RelationGraph(columns, fks), nil
}

func listViews(rc *plugin.RequestContext) (any, error) {
	return relationList(rc, []string{"v", "m"}, "view")
}

func relationList(rc *plugin.RequestContext, kinds []string, refKind string) (any, error) {
	database := paramOf(rc, "database")
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	schema, err := sqldb.OptionalIdentifier(paramOf(rc, "schema"))
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT c.relname AS name, n.nspname AS schema, pg_get_userbyid(c.relowner) AS owner,
       c.reltuples::bigint AS rows, pg_total_relation_size(c.oid) AS size,
       CASE WHEN c.relkind IN ('v','m') THEN false ELSE NULL END AS updatable
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind = ANY($1) AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
  AND ($2::text = '' OR n.nspname = $2)
ORDER BY n.nspname, c.relname`, []any{kinds, schema})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name, ns := fmt.Sprint(r["name"]), fmt.Sprint(r["schema"])
		r["ref"] = plugin.ResourceIdentity{Kind: refKind, Scope: database, Namespace: ns, Name: name, UID: database + "." + ns + "." + name}
	}
	return pageRows(rc, rows)
}

func listFunctions(rc *plugin.RequestContext) (any, error) {
	database := paramOf(rc, "database")
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	schema, err := sqldb.OptionalIdentifier(paramOf(rc, "schema"))
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT p.oid::text AS oid, p.proname AS name, n.nspname AS schema,
       pg_get_function_arguments(p.oid) AS arguments,
       pg_get_function_result(p.oid) AS returns,
       l.lanname AS language
FROM pg_proc p
JOIN pg_namespace n ON n.oid = p.pronamespace
JOIN pg_language l ON l.oid = p.prolang
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
  AND ($1::text = '' OR n.nspname = $1)
ORDER BY n.nspname, p.proname`, []any{schema})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name, ns, oid := fmt.Sprint(r["name"]), fmt.Sprint(r["schema"]), fmt.Sprint(r["oid"])
		r["ref"] = plugin.ResourceIdentity{Kind: "function", Scope: database, Namespace: ns, Name: name, UID: oid}
	}
	return pageRows(rc, rows)
}

func listSequences(rc *plugin.RequestContext) (any, error) {
	database := paramOf(rc, "database")
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	schema, err := sqldb.OptionalIdentifier(paramOf(rc, "schema"))
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT sequence_name AS name, sequence_schema AS schema, data_type AS "dataType",
       start_value AS start, increment AS increment
FROM information_schema.sequences
WHERE ($1::text = '' OR sequence_schema = $1)
ORDER BY sequence_schema, sequence_name`, []any{schema})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name, ns := fmt.Sprint(r["name"]), fmt.Sprint(r["schema"])
		r["ref"] = plugin.ResourceIdentity{Kind: "sequence", Scope: database, Namespace: ns, Name: name, UID: database + "." + ns + "." + name}
	}
	return pageRows(rc, rows)
}

func tableColumnsRoute(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT column_name AS name, data_type AS type, is_nullable = 'YES' AS nullable,
       column_default AS default, identity_generation AS identity, ordinal_position AS position
FROM information_schema.columns
WHERE table_schema = $1 AND table_name = $2
ORDER BY ordinal_position`, []any{schema, table})
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i]["schema"] = schema
		rows[i]["table"] = table
		dbType := fmt.Sprint(rows[i]["type"])
		readOnly := fmt.Sprint(rows[i]["identity"]) != "" && rows[i]["identity"] != nil
		sqldb.AnnotateTableColumn(rows[i], dbType, readOnly)
	}
	return pageRows(rc, rows)
}

func tableIndexes(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT i.relname AS name, ix.indisunique AS unique, ix.indisprimary AS primary,
       pg_get_indexdef(ix.indexrelid) AS definition
FROM pg_index ix
JOIN pg_class t ON t.oid = ix.indrelid
JOIN pg_class i ON i.oid = ix.indexrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE n.nspname = $1 AND t.relname = $2
ORDER BY i.relname`, []any{schema, table})
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i]["schema"] = schema
		rows[i]["table"] = table
	}
	return pageRows(rc, rows)
}

func tableConstraints(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT con.conname AS name,
       CASE con.contype WHEN 'p' THEN 'primary key' WHEN 'f' THEN 'foreign key' WHEN 'u' THEN 'unique' WHEN 'c' THEN 'check' ELSE con.contype::text END AS type,
       pg_get_constraintdef(con.oid) AS definition
FROM pg_constraint con
JOIN pg_class t ON t.oid = con.conrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE n.nspname = $1 AND t.relname = $2
ORDER BY con.conname`, []any{schema, table})
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i]["schema"] = schema
		rows[i]["table"] = table
	}
	return pageRows(rc, rows)
}

func tableDDL(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	cols, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT column_name AS name, data_type AS type, is_nullable = 'YES' AS nullable, column_default AS default
FROM information_schema.columns
WHERE table_schema = $1 AND table_name = $2
ORDER BY ordinal_position`, []any{schema, table})
	if err != nil {
		return nil, err
	}
	if len(cols) == 0 {
		return nil, plugin.ErrNotFound
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", sqldb.Qualified(schema, table))
	for i, c := range cols {
		line := "    " + sqldb.QuoteIdent(fmt.Sprint(c["name"])) + " " + fmt.Sprint(c["type"])
		if c["nullable"] == false {
			line += " NOT NULL"
		}
		if d, ok := c["default"].(string); ok && d != "" {
			line += " DEFAULT " + d
		}
		if i < len(cols)-1 {
			line += ","
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	b.WriteString(");")
	return plugin.TableRow{"schema": schema, "name": table, "definition": b.String()}, nil
}

func viewDefinition(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	_, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	var def sql.NullString
	if err := pool.QueryRow(rc.Ctx, `SELECT pg_get_viewdef(($1 || '.' || $2)::regclass, true)`, schema, table).Scan(&def); err != nil {
		return nil, pgErr(err)
	}
	return plugin.TableRow{"schema": schema, "name": table, "definition": def.String}, nil
}

func functionDefinition(rc *plugin.RequestContext) (any, error) {
	oid, err := strconv.Atoi(rc.Param("oid"))
	if err != nil || oid <= 0 {
		return nil, fmt.Errorf("%w: function oid is invalid", plugin.ErrInvalidInput)
	}
	_, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	var def string
	if err := pool.QueryRow(rc.Ctx, `SELECT pg_get_functiondef($1::oid)`, oid).Scan(&def); err != nil {
		return nil, pgErr(err)
	}
	return plugin.TableRow{"definition": def}, nil
}

func sequenceOverview(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT * FROM information_schema.sequences
WHERE sequence_schema = $1 AND sequence_name = $2`, []any{schema, table})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.ErrNotFound
	}
	return rows[0], nil
}
