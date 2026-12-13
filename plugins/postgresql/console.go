package postgresql

import (
	"fmt"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func consoleRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "postgresql.console.databases", Method: plugin.MethodGet, Path: "/console/databases", Permission: "postgresql.databases.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.console.databases", Handle: consoleDatabases},
		{ID: "postgresql.console.schemas", Method: plugin.MethodGet, Path: "/console/schemas", Permission: "postgresql.schemas.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.console.schemas", Handle: consoleSchemas},
	}
}

// consoleControls are the database and schema pickers of a SQL console. The
// schema list follows the picked database.
func consoleControls() []plugin.StreamControl {
	return []plugin.StreamControl{
		{Param: "database", Label: "Database", OptionsSource: &plugin.DataSource{RouteID: "postgresql.console.databases"}},
		{Param: "schema", Label: "Schema", OptionsSource: &plugin.DataSource{RouteID: "postgresql.console.schemas", Params: map[string]string{"database": "${control.database}"}}},
	}
}

// consoleDatabases lists the connectable databases, the connection's own
// first, so a console without a chosen database starts there.
func consoleDatabases(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT d.datname AS name
FROM pg_database d
WHERE d.datallowconn AND NOT d.datistemplate AND has_database_privilege(d.datname, 'CONNECT')
ORDER BY d.datname <> current_database(), d.datname`, nil)
	if err != nil {
		return nil, err
	}
	return optionPage(rows), nil
}

// consoleSchemas lists the schemas the user can use, the current one first.
func consoleSchemas(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT n.nspname AS name
FROM pg_namespace n
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema' AND has_schema_privilege(n.oid, 'USAGE')
ORDER BY n.nspname IS DISTINCT FROM current_schema(), n.nspname`, nil)
	if err != nil {
		return nil, err
	}
	return optionPage(rows), nil
}

func optionPage(rows []plugin.TableRow) plugin.Page[plugin.Option] {
	items := make([]plugin.Option, 0, len(rows))
	for _, r := range rows {
		name := fmt.Sprint(r["name"])
		items = append(items, plugin.Option{Label: name, Value: name})
	}
	total := len(items)
	return plugin.Page[plugin.Option]{Items: items, Total: &total}
}
