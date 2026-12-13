package mysql

import (
	"fmt"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func consoleRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "mysql.console.databases", Method: plugin.MethodGet, Path: "/console/databases", Permission: "mysql.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.console.databases", Handle: consoleDatabases},
	}
}

func consoleControls() []plugin.StreamControl {
	return []plugin.StreamControl{
		{Param: "database", Label: "Database", OptionsSource: &plugin.DataSource{RouteID: "mysql.console.databases"}},
	}
}

// consoleDatabases lists the databases a console can use, the connection's
// default first, so a console without a chosen database starts there.
func consoleDatabases(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `
SELECT SCHEMA_NAME AS name
FROM information_schema.SCHEMATA
WHERE SCHEMA_NAME NOT IN ('information_schema', 'performance_schema', 'sys')
ORDER BY SCHEMA_NAME <> COALESCE(DATABASE(), ''), SCHEMA_NAME`, nil)
	if err != nil {
		return nil, err
	}
	items := make([]plugin.Option, 0, len(rows))
	for _, r := range rows {
		name := fmt.Sprint(r["name"])
		items = append(items, plugin.Option{Label: name, Value: name})
	}
	total := len(items)
	return plugin.Page[plugin.Option]{Items: items, Total: &total}, nil
}
