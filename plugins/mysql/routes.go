package mysql

import (
	"database/sql"
	"errors"
	"strings"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type actionResult struct {
	OK bool `json:"ok"`
}

var (
	myIdent = sqldb.MySQLIdentifiers
	dialect = sqldb.Dialect{
		QuoteIdent: quoteIdent, Placeholder: sqldb.QuestionPlaceholder, Identifiers: myIdent,
		JSONEqual: func(col, ph string) string { return col + " = CAST(" + ph + " AS JSON)" },
		JSONText: func(col string) string {
			return "LOWER(CAST(" + col + " AS CHAR CHARACTER SET utf8mb4)) COLLATE utf8mb4_bin"
		},
	}
)

func routes() []plugin.Route {
	return []plugin.Route{
		{ID: "mysql.databases.tree", Method: plugin.MethodGet, Path: "/tree/databases", Permission: "mysql.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.databases.tree", Handle: treeDatabases},
		{ID: "mysql.relations.tree", Method: plugin.MethodGet, Path: "/tree/relations", Permission: "mysql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.relations.tree", Handle: treeRelations},
		{ID: "mysql.databases.list", Method: plugin.MethodGet, Path: "/databases", Permission: "mysql.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.databases.list", Handle: listDatabases},
		{ID: "mysql.database.overview", Method: plugin.MethodGet, Path: "/databases/{database}/overview", Permission: "mysql.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.database.overview", Handle: databaseOverview},
		{ID: "mysql.tables.list", Method: plugin.MethodGet, Path: "/tables", Permission: "mysql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.tables.list", Handle: listTables},
		{ID: "mysql.relations.graph", Method: plugin.MethodGet, Path: "/relations/graph", Permission: "mysql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.relations.graph", Handle: relationGraph},
		{ID: "mysql.views.list", Method: plugin.MethodGet, Path: "/views", Permission: "mysql.views.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.views.list", Handle: listViews},
		{ID: "mysql.view.drop", Method: plugin.MethodDelete, Path: "/views/{database}/{view}", Permission: "mysql.views.delete", Risk: plugin.RiskDestructive, AuditEvent: "mysql.view.drop", Handle: dropView},
		{ID: "mysql.routines.list", Method: plugin.MethodGet, Path: "/routines", Permission: "mysql.routines.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.routines.list", Handle: listRoutines},
		{ID: "mysql.users.tree", Method: plugin.MethodGet, Path: "/tree/users", Permission: "mysql.users.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.users.tree", Handle: treeUsers},
		{ID: "mysql.users.list", Method: plugin.MethodGet, Path: "/users", Permission: "mysql.users.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.users.list", Handle: listUsers},
		{ID: "mysql.user.overview", Method: plugin.MethodGet, Path: "/users/{host}/{user}/overview", Permission: "mysql.users.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.user.overview", Handle: userOverview},
		{ID: "mysql.table.rows", Method: plugin.MethodGet, Path: "/tables/{database}/{table}/rows", Permission: "mysql.tables.data.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.table.rows", Handle: tableRows},
		{ID: "mysql.view.rows", Method: plugin.MethodGet, Path: "/views/{database}/{table}/rows", Permission: "mysql.views.data.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.view.rows", Handle: tableRows},
		{ID: "mysql.table.columns", Method: plugin.MethodGet, Path: "/tables/{database}/{table}/columns", Permission: "mysql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.table.columns", Handle: tableColumnsRoute},
		{ID: "mysql.table.indexes", Method: plugin.MethodGet, Path: "/tables/{database}/{table}/indexes", Permission: "mysql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.table.indexes", Handle: tableIndexes},
		{ID: "mysql.table.constraints", Method: plugin.MethodGet, Path: "/tables/{database}/{table}/constraints", Permission: "mysql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.table.constraints", Handle: tableConstraints},
		{ID: "mysql.table.ddl", Method: plugin.MethodGet, Path: "/tables/{database}/{table}/ddl", Permission: "mysql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.table.ddl", Handle: tableDDL},
		{ID: "mysql.view.definition", Method: plugin.MethodGet, Path: "/views/{database}/{table}/definition", Permission: "mysql.views.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.view.definition", Handle: viewDefinition},
		{ID: "mysql.routine.definition", Method: plugin.MethodGet, Path: "/routines/{id}/definition", Permission: "mysql.routines.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.routine.definition", Handle: routineDefinition},
		{ID: "mysql.completion", Method: plugin.MethodGet, Path: "/completion", Permission: "mysql.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.completion", Handle: completionRoute},
		{ID: "mysql.table.row.insert", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/rows", Permission: "mysql.tables.data.write", Risk: plugin.RiskWrite, AuditEvent: "mysql.table.row.insert", Handle: insertRow},
		{ID: "mysql.table.row.update", Method: plugin.MethodPatch, Path: "/tables/{database}/{table}/rows", Permission: "mysql.tables.data.write", Risk: plugin.RiskWrite, AuditEvent: "mysql.table.row.update", Handle: updateRow},
		{ID: "mysql.table.row.delete", Method: plugin.MethodDelete, Path: "/tables/{database}/{table}/rows", Permission: "mysql.tables.data.delete", Risk: plugin.RiskDestructive, AuditEvent: "mysql.table.row.delete", Handle: deleteRow},
		{ID: "mysql.database.create", Method: plugin.MethodPost, Path: "/databases", Permission: "mysql.databases.write", Risk: plugin.RiskWrite, AuditEvent: "mysql.database.create", Input: databaseCreateSchema(), Handle: createDatabase},
		{ID: "mysql.database.drop", Method: plugin.MethodDelete, Path: "/databases/{database}", Permission: "mysql.databases.delete", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "mysql.database.drop", Handle: dropDatabase},
		{ID: "mysql.table.create", Method: plugin.MethodPost, Path: "/databases/{database}/tables", Permission: "mysql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "mysql.table.create", Input: tableCreateSchema(), Handle: createTable},
		{ID: "mysql.table.rename", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/rename", Permission: "mysql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "mysql.table.rename", Input: tableRenameSchema(), Handle: renameTable},
		{ID: "mysql.column.add", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/columns", Permission: "mysql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "mysql.column.add", Input: columnAddSchema(), Handle: addColumn},
		{ID: "mysql.column.alter", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/columns/alter", Permission: "mysql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "mysql.column.alter", Input: columnAlterSchema(), Handle: alterColumn},
		{ID: "mysql.column.drop", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/columns/drop", Permission: "mysql.tables.write", Risk: plugin.RiskDestructive, AuditEvent: "mysql.column.drop", Handle: dropColumn},
		{ID: "mysql.constraint.add", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/constraints", Permission: "mysql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "mysql.constraint.add", Input: constraintAddSchema(), Handle: addConstraint},
		{ID: "mysql.constraint.drop", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/constraints/drop", Permission: "mysql.tables.write", Risk: plugin.RiskDestructive, AuditEvent: "mysql.constraint.drop", Handle: dropConstraint},
		{ID: "mysql.index.create", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/indexes", Permission: "mysql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "mysql.index.create", Input: indexCreateSchema(), Handle: createIndex},
		{ID: "mysql.index.drop", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/indexes/drop", Permission: "mysql.tables.write", Risk: plugin.RiskDestructive, AuditEvent: "mysql.index.drop", Handle: dropIndex},
		{ID: "mysql.table.truncate", Method: plugin.MethodPost, Path: "/tables/{database}/{table}/truncate", Permission: "mysql.tables.delete", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "mysql.table.truncate", Handle: truncateTable},
		{ID: "mysql.table.drop", Method: plugin.MethodDelete, Path: "/tables/{database}/{table}", Permission: "mysql.tables.delete", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "mysql.table.drop", Handle: dropTable},
		{ID: "mysql.user.create", Method: plugin.MethodPost, Path: "/users", Permission: "mysql.users.write", Risk: plugin.RiskPrivileged, AuditEvent: "mysql.user.create", Input: userCreateSchema(), Handle: createUser},
		{ID: "mysql.user.grant", Method: plugin.MethodPost, Path: "/users/{host}/{user}/grant", Permission: "mysql.users.write", Risk: plugin.RiskPrivileged, AuditEvent: "mysql.user.grant", Input: userGrantSchema(), Handle: grantUser},
		{ID: "mysql.user.drop", Method: plugin.MethodDelete, Path: "/users/{host}/{user}", Permission: "mysql.users.delete", Risk: plugin.RiskDestructive, AuditEvent: "mysql.user.drop", Handle: dropUser},
		{ID: "mysql.query", Method: plugin.MethodWS, Path: "/query", Permission: "mysql.query.execute", Risk: plugin.RiskPrivileged, AuditEvent: "mysql.query", Stream: queryStream},
		{ID: "mysql.query.cancel", Method: plugin.MethodPost, Path: "/query/cancel", Permission: "mysql.query.cancel", Risk: plugin.RiskWrite, AuditEvent: "mysql.query.cancel", Handle: cancelQuery},
	}
}

func mysqlSession(rc *plugin.RequestContext) (*Session, error) {
	return unwrap(rc.Session)
}

func ensureWritable(s *Session) error {
	return plugin.CheckWritable(s.opts.ReadOnly)
}

func mysqlErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return plugin.ErrNotFound
	}
	var me *mysqldriver.MySQLError
	if !errors.As(err, &me) {
		return sqldb.DriverError(plugin.ErrUnavailable, err, nil)
	}
	if deniedByServer(me.Number) {
		return sqldb.DriverError(plugin.ErrForbidden, err, me)
	}
	return sqldb.DriverError(plugin.ErrUnavailable, err, me)
}

func tableIdent(rc *plugin.RequestContext) (string, string, error) {
	database, err := myIdent.Existing(rc.Param("database"))
	if err != nil {
		return "", "", err
	}
	table, err := myIdent.Existing(rc.Param("table"))
	if err != nil {
		return "", "", err
	}
	return database, table, nil
}

func qualified(database, name string) string {
	return quoteIdent(database) + "." + quoteIdent(name)
}

func quoteIdent(s string) string {
	return "`" + strings.ReplaceAll(s, "`", "``") + "`"
}
