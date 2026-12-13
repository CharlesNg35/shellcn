package postgresql

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type actionResult struct {
	OK bool `json:"ok"`
}

var (
	pgIdent = sqldb.PostgresIdentifiers
	dialect = sqldb.Dialect{QuoteIdent: sqldb.QuoteIdent, Placeholder: sqldb.DollarPlaceholder, Identifiers: pgIdent}
)

func routes() []plugin.Route {
	return []plugin.Route{
		// Sidebar tree: Databases -> Schemas -> Tables/Views.
		{ID: "postgresql.tree.databases", Method: plugin.MethodGet, Path: "/tree/databases", Permission: "postgresql.databases.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.tree.databases", Handle: treeDatabases},
		{ID: "postgresql.tree.schemas", Method: plugin.MethodGet, Path: "/tree/schemas", Permission: "postgresql.schemas.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.tree.schemas", Handle: treeSchemas},
		{ID: "postgresql.tree.relations", Method: plugin.MethodGet, Path: "/tree/relations", Permission: "postgresql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.tree.relations", Handle: treeRelations},

		// Catalog lists.
		{ID: "postgresql.databases.list", Method: plugin.MethodGet, Path: "/databases", Permission: "postgresql.databases.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.databases.list", Handle: listDatabases},
		{ID: "postgresql.database.overview", Method: plugin.MethodGet, Path: "/databases/{database}/overview", Permission: "postgresql.databases.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.database.overview", Handle: databaseOverview},
		{ID: "postgresql.schemas.list", Method: plugin.MethodGet, Path: "/schemas", Permission: "postgresql.schemas.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.schemas.list", Handle: listSchemas},
		{ID: "postgresql.schema.overview", Method: plugin.MethodGet, Path: "/schemas/{schema}/overview", Permission: "postgresql.schemas.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.schema.overview", Handle: schemaOverview},
		{ID: "postgresql.tables.list", Method: plugin.MethodGet, Path: "/tables", Permission: "postgresql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.tables.list", Handle: listTables},
		{ID: "postgresql.relations.graph", Method: plugin.MethodGet, Path: "/relations/graph", Permission: "postgresql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.relations.graph", Handle: relationGraph},
		{ID: "postgresql.views.list", Method: plugin.MethodGet, Path: "/views", Permission: "postgresql.views.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.views.list", Handle: listViews},
		{ID: "postgresql.view.drop", Method: plugin.MethodDelete, Path: "/views/{schema}/{view}", Permission: "postgresql.views.delete", Risk: plugin.RiskDestructive, AuditEvent: "postgresql.view.drop", Handle: dropView},
		{ID: "postgresql.functions.list", Method: plugin.MethodGet, Path: "/functions", Permission: "postgresql.functions.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.functions.list", Handle: listFunctions},
		{ID: "postgresql.sequences.list", Method: plugin.MethodGet, Path: "/sequences", Permission: "postgresql.sequences.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.sequences.list", Handle: listSequences},

		// Table data + structure.
		{ID: "postgresql.table.rows", Method: plugin.MethodGet, Path: "/tables/{schema}/{table}/rows", Permission: "postgresql.tables.data.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.table.rows", Handle: tableRows},
		{ID: "postgresql.view.rows", Method: plugin.MethodGet, Path: "/views/{schema}/{table}/rows", Permission: "postgresql.views.data.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.view.rows", Handle: tableRows},
		{ID: "postgresql.table.columns", Method: plugin.MethodGet, Path: "/tables/{schema}/{table}/columns", Permission: "postgresql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.table.columns", Handle: tableColumnsRoute},
		{ID: "postgresql.table.indexes", Method: plugin.MethodGet, Path: "/tables/{schema}/{table}/indexes", Permission: "postgresql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.table.indexes", Handle: tableIndexes},
		{ID: "postgresql.table.constraints", Method: plugin.MethodGet, Path: "/tables/{schema}/{table}/constraints", Permission: "postgresql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.table.constraints", Handle: tableConstraints},
		{ID: "postgresql.table.ddl", Method: plugin.MethodGet, Path: "/tables/{schema}/{table}/ddl", Permission: "postgresql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.table.ddl", Handle: tableDDL},
		{ID: "postgresql.view.definition", Method: plugin.MethodGet, Path: "/views/{schema}/{table}/definition", Permission: "postgresql.views.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.view.definition", Handle: viewDefinition},
		{ID: "postgresql.function.definition", Method: plugin.MethodGet, Path: "/functions/{oid}/definition", Permission: "postgresql.functions.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.function.definition", Handle: functionDefinition},
		{ID: "postgresql.sequence.overview", Method: plugin.MethodGet, Path: "/sequences/{schema}/{table}/overview", Permission: "postgresql.sequences.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.sequence.overview", Handle: sequenceOverview},
		{ID: "postgresql.completion", Method: plugin.MethodGet, Path: "/completion", Permission: "postgresql.schemas.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.completion", Handle: completionRoute},

		// Inline data-grid row mutations.
		{ID: "postgresql.table.row.insert", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/rows", Permission: "postgresql.tables.data.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.table.row.insert", Handle: insertRow},
		{ID: "postgresql.table.row.update", Method: plugin.MethodPatch, Path: "/tables/{schema}/{table}/rows", Permission: "postgresql.tables.data.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.table.row.update", Handle: updateRow},
		{ID: "postgresql.table.row.delete", Method: plugin.MethodDelete, Path: "/tables/{schema}/{table}/rows", Permission: "postgresql.tables.data.delete", Risk: plugin.RiskDestructive, AuditEvent: "postgresql.table.row.delete", Handle: deleteRow},

		// DDL.
		{ID: "postgresql.database.create", Method: plugin.MethodPost, Path: "/databases", Permission: "postgresql.databases.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.database.create", Input: databaseCreateSchema(), Handle: createDatabase},
		{ID: "postgresql.database.drop", Method: plugin.MethodDelete, Path: "/databases/{database}", Permission: "postgresql.databases.delete", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "postgresql.database.drop", Handle: dropDatabase},
		{ID: "postgresql.schema.create", Method: plugin.MethodPost, Path: "/schemas", Permission: "postgresql.schemas.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.schema.create", Input: schemaCreateSchema(), Handle: createSchema},
		{ID: "postgresql.schema.drop", Method: plugin.MethodDelete, Path: "/schemas/{schema}", Permission: "postgresql.schemas.delete", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "postgresql.schema.drop", Handle: dropSchema},
		{ID: "postgresql.table.create", Method: plugin.MethodPost, Path: "/schemas/{schema}/tables", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.table.create", Input: tableCreateSchema(), Handle: createTable},
		{ID: "postgresql.table.create.in_database", Method: plugin.MethodPost, Path: "/databases/{database}/tables", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.table.create", Input: tableCreateInDatabaseSchema(), Handle: createTable},
		{ID: "postgresql.column.add", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/columns", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.column.add", Input: columnAddSchema(), Handle: addColumn},
		{ID: "postgresql.column.drop", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/columns/drop", Permission: "postgresql.tables.write", Risk: plugin.RiskDestructive, AuditEvent: "postgresql.column.drop", Handle: dropColumn},
		{ID: "postgresql.column.rename", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/columns/rename", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.column.rename", Input: columnRenameSchema(), Handle: renameColumn},
		{ID: "postgresql.column.alter", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/columns/alter", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.column.alter", Input: columnAlterSchema(), Handle: alterColumn},
		{ID: "postgresql.constraint.add", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/constraints", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.constraint.add", Input: constraintAddSchema(), Handle: addConstraint},
		{ID: "postgresql.constraint.drop", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/constraints/drop", Permission: "postgresql.tables.write", Risk: plugin.RiskDestructive, AuditEvent: "postgresql.constraint.drop", Handle: dropConstraint},
		{ID: "postgresql.table.rename", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/rename", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.table.rename", Input: tableRenameSchema(), Handle: renameTable},
		{ID: "postgresql.index.create", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/indexes", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.index.create", Input: indexCreateSchema(), Handle: createIndex},
		{ID: "postgresql.index.drop", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/indexes/drop", Permission: "postgresql.tables.write", Risk: plugin.RiskDestructive, AuditEvent: "postgresql.index.drop", Handle: dropIndex},
		{ID: "postgresql.table.truncate", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/truncate", Permission: "postgresql.tables.delete", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "postgresql.table.truncate", Handle: truncateTable},
		{ID: "postgresql.table.drop", Method: plugin.MethodDelete, Path: "/tables/{schema}/{table}", Permission: "postgresql.tables.delete", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "postgresql.table.drop", Handle: dropTable},

		// Query editor (scoped to the active database).
		{ID: "postgresql.query", Method: plugin.MethodWS, Path: "/query", Permission: "postgresql.query.execute", Risk: plugin.RiskPrivileged, AuditEvent: "postgresql.query", Stream: queryStream},
		{ID: "postgresql.query.cancel", Method: plugin.MethodPost, Path: "/query/cancel", Permission: "postgresql.query.cancel", Risk: plugin.RiskWrite, AuditEvent: "postgresql.query.cancel", Handle: cancelQuery},
	}
}

func pgSession(rc *plugin.RequestContext) (*Session, error) {
	return unwrap(rc.Session)
}

// paramOf reads a value that may arrive as a path param ({name}) or as a plain
// query param (p.name) when the route template does not declare it.
func paramOf(rc *plugin.RequestContext, name string) string {
	if v := rc.Param(name); v != "" {
		return v
	}
	return rc.Query().Get("p." + name)
}

// dbPool resolves the session plus the pool for the request's target database
// (the "database" param; empty means the connection's configured database).
func dbPool(rc *plugin.RequestContext) (*Session, *pgxpool.Pool, error) {
	s, err := pgSession(rc)
	if err != nil {
		return nil, nil, err
	}
	pool, err := s.poolFor(rc.Ctx, paramOf(rc, "database"))
	if err != nil {
		return nil, nil, err
	}
	return s, pool, nil
}

const relationGraphSQL = `
SELECT con.conname AS constraint_name,
       cn.nspname AS child_schema, cc.relname AS child_table, ca.attname AS child_column,
       pn.nspname AS parent_schema, pc.relname AS parent_table, pa.attname AS parent_column
FROM pg_constraint con
JOIN pg_class cc ON cc.oid = con.conrelid
JOIN pg_namespace cn ON cn.oid = cc.relnamespace
JOIN pg_class pc ON pc.oid = con.confrelid
JOIN pg_namespace pn ON pn.oid = pc.relnamespace
JOIN LATERAL unnest(con.conkey) WITH ORDINALITY AS ck(attnum, ord) ON true
JOIN LATERAL unnest(con.confkey) WITH ORDINALITY AS pk(attnum, ord) ON pk.ord = ck.ord
JOIN pg_attribute ca ON ca.attrelid = con.conrelid AND ca.attnum = ck.attnum
JOIN pg_attribute pa ON pa.attrelid = con.confrelid AND pa.attnum = pk.attnum
WHERE con.contype = 'f' AND cn.nspname !~ '^pg_' AND cn.nspname <> 'information_schema'
  AND ($1::text = '' OR cn.nspname = $1)
  AND (has_table_privilege(cc.oid, 'SELECT') OR has_any_column_privilege(cc.oid, 'SELECT'))
  AND (has_table_privilege(pc.oid, 'SELECT') OR has_any_column_privilege(pc.oid, 'SELECT'))
ORDER BY con.conname, ck.ord`

const relationColumnsSQL = `
SELECT n.nspname AS table_schema, c.relname AS table_name, a.attname AS column_name,
       format_type(a.atttypid, a.atttypmod) AS data_type,
       COALESCE(a.attnum = ANY(i.indkey), false) AS is_pk
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
LEFT JOIN pg_index i ON i.indrelid = c.oid AND i.indisprimary
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f')
  AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
  AND ($1::text = '' OR n.nspname = $1)
  AND (has_table_privilege(c.oid, 'SELECT') OR has_any_column_privilege(c.oid, 'SELECT'))
ORDER BY n.nspname, c.relname, a.attnum`

func ensureWritable(s *Session) error {
	if s.opts.ReadOnly {
		return fmt.Errorf("%w: read-only mode blocks write operations", plugin.ErrForbidden)
	}
	return nil
}

func pgErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return plugin.ErrNotFound
	}
	sentinel := plugin.ErrUnavailable
	if deniedByServer(err) {
		sentinel = plugin.ErrForbidden
	}
	var driver *pgconn.PgError
	if errors.As(err, &driver) {
		return sqldb.DriverError(sentinel, err, driver)
	}
	return sqldb.DriverError(sentinel, err, nil)
}

func tableIdent(rc *plugin.RequestContext) (string, string, error) {
	schema, err := pgIdent.Existing(paramOf(rc, "schema"))
	if err != nil {
		return "", "", err
	}
	table, err := pgIdent.Existing(paramOf(rc, "table"))
	if err != nil {
		return "", "", err
	}
	return schema, table, nil
}
