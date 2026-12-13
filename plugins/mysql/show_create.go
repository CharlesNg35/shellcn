package mysql

import (
	"fmt"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func tableDDL(rc *plugin.RequestContext) (any, error) {
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	return showCreate(rc, "TABLE", database, table, "Create Table", "Create View")
}

func viewDefinition(rc *plugin.RequestContext) (any, error) {
	database, view, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	return showCreate(rc, "VIEW", database, view, "Create View")
}

func routineDefinition(rc *plugin.RequestContext) (any, error) {
	database, routineType, routine, err := parseRoutineID(rc.Param("id"))
	if err != nil {
		return nil, err
	}
	column := "Create Procedure"
	if routineType == "FUNCTION" {
		column = "Create Function"
	}
	return showCreate(rc, routineType, database, routine, column)
}

// showCreate returns the server's own CREATE statement for an object, the
// exact text a dump would contain. objectType is a fixed keyword and the
// names are validated identifiers.
func showCreate(rc *plugin.RequestContext, objectType, database, name string, columns ...string) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, "SHOW CREATE "+objectType+" "+qualified(database, name), nil)
	if err != nil {
		return nil, mysqlErr(err)
	}
	if len(rows) == 0 {
		return nil, plugin.ErrNotFound
	}
	definition, ok := createColumn(rows[0], columns)
	if !ok {
		return nil, fmt.Errorf("%w: the server did not return the %s definition", plugin.ErrUnavailable, strings.ToLower(objectType))
	}
	if definition == "" {
		definition = fmt.Sprintf("-- The definition of %s is hidden: it needs SHOW_ROUTINE or ownership of the %s.", qualified(database, name), strings.ToLower(objectType))
	}
	return plugin.TableRow{"database": database, "name": name, "definition": terminated(definition)}, nil
}

func createColumn(row plugin.TableRow, columns []string) (string, bool) {
	for key, value := range row {
		for _, want := range columns {
			if strings.EqualFold(key, want) {
				if value == nil {
					return "", true
				}
				return fmt.Sprint(value), true
			}
		}
	}
	return "", false
}

func terminated(definition string) string {
	trimmed := strings.TrimRight(definition, " \t\r\n")
	if trimmed == "" || strings.HasPrefix(trimmed, "--") || strings.HasSuffix(trimmed, ";") {
		return trimmed
	}
	return trimmed + ";"
}

// sqlDocument shows a definition route's SQL as highlighted text.
func sqlDocument() plugin.DocumentConfig {
	return plugin.DocumentConfig{ContentField: "definition", Language: "mysql"}
}
