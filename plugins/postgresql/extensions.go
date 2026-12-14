package postgresql

import (
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func extensionRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "postgresql.extensions.list", Method: plugin.MethodGet, Path: "/databases/{database}/extensions", Permission: "postgresql.extensions.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.extensions.list", Handle: listExtensions},
		{ID: "postgresql.extension.create", Method: plugin.MethodPost, Path: "/databases/{database}/extensions", Permission: "postgresql.extensions.write", Risk: plugin.RiskPrivileged, AuditEvent: "postgresql.extension.create", Input: extensionCreateSchema(), Handle: createExtension},
		{ID: "postgresql.extension.update", Method: plugin.MethodPost, Path: "/databases/{database}/extensions/{name}/update", Permission: "postgresql.extensions.write", Risk: plugin.RiskPrivileged, AuditEvent: "postgresql.extension.update", Handle: updateExtension},
		{ID: "postgresql.extension.drop", Method: plugin.MethodPost, Path: "/databases/{database}/extensions/{name}/drop", Permission: "postgresql.extensions.delete", Risk: plugin.RiskDestructive, CriticalWhen: cascadeOn(), AuditEvent: "postgresql.extension.drop", Input: extensionDropSchema(), Handle: dropExtension},
	}
}

func cascadeOn() *plugin.Condition {
	return &plugin.Condition{AllOf: []plugin.Rule{{Field: "cascade", Op: plugin.OpEq, Value: true}}}
}

func extensionActions() []plugin.Action {
	params := map[string]string{"database": "${panel.uid}", "name": "${record.name}"}
	installed := &plugin.Condition{AllOf: []plugin.Rule{{Field: "installed", Op: plugin.OpEq, Value: true}}}
	return []plugin.Action{
		{ID: "postgresql.extension.create", Label: "Install extension", Icon: plugin.Lucide("puzzle"), RouteID: "postgresql.extension.create", Params: map[string]string{"database": "${resource.uid}"}, Confirm: true, ConfirmText: "An extension runs with the server's rights; some, such as dblink or file_fdw, reach the network or the server's files.", OnSuccess: &plugin.ActionSuccess{SelectTab: "extensions"}},
		{ID: "postgresql.extension.update", Label: "Update", Icon: plugin.Lucide("arrow-up-circle"), RouteID: "postgresql.extension.update", Confirm: true, ConfirmText: "The update script runs with the server's rights and can change the extension's objects.", Params: params, Target: "${record.name}", Noun: &plugin.Noun{One: "extension", Other: "extensions"}, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "upgradable", Op: plugin.OpEq, Value: true}}}, OnSuccess: &plugin.ActionSuccess{SelectTab: "extensions"}},
		{ID: "postgresql.extension.drop", Label: "Drop extension", Icon: plugin.Lucide("trash-2"), RouteID: "postgresql.extension.drop", Params: params, Target: "${record.name}", Confirm: true, ConfirmText: "Its types, functions and operators are removed from this database.", ConfirmNotes: []plugin.ConfirmNote{{When: cascadeOn(), Text: "Every object that depends on it is dropped too."}}, Noun: &plugin.Noun{One: "extension", Other: "extensions"}, VisibleWhen: installed, OnSuccess: &plugin.ActionSuccess{SelectTab: "extensions"}},
	}
}

func extensionsTab() plugin.Panel {
	return plugin.Panel{
		Key: "extensions", Label: "Extensions", Icon: plugin.Lucide("puzzle"), Type: plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: "postgresql.extensions.list", Params: map[string]string{"database": "${resource.uid}"}},
		Config: plugin.TableConfig{
			Columns:      extensionColumns(),
			ActionIDs:    []string{"postgresql.extension.create"},
			RowActionIDs: []string{"postgresql.extension.update", "postgresql.extension.drop"},
			EmptyText:    "No extensions are available on this server.",
			Exportable:   true,
		},
	}
}

func extensionColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Extension", Sortable: true, Filterable: true},
		{Key: "installed", Label: "Installed", Type: plugin.ColumnBool, Sortable: true, Filterable: true, BoolLabels: []string{"Installed", "Not installed"}},
		{Key: "version", Label: "Version"},
		{Key: "available", Label: "Available"},
		{Key: "schema", Label: "Schema", Sortable: true, Filterable: true},
		{Key: "comment", Label: "Description"},
	}
}

func extensionCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Extension", Fields: []plugin.Field{
		{Key: "name", Label: "Extension", Type: plugin.FieldAutocomplete, Required: true, OptionsSource: &plugin.DataSource{RouteID: "postgresql.extensions.list", Params: map[string]string{"database": "${resource.uid}", "available": "1"}}, OptionValue: "name", Help: "An extension the server ships that this database does not have yet."},
		{Key: "schema", Label: "Schema", Type: plugin.FieldAutocomplete, OptionsSource: &plugin.DataSource{RouteID: "postgresql.schemas.list", Params: map[string]string{"database": "${resource.uid}"}}, OptionValue: "name", Help: "Where its objects go. Empty uses the extension's default."},
		{Key: "cascade", Label: "Also install the extensions it requires", Type: plugin.FieldToggle},
	}}}}
}

func extensionDropSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Drop", Fields: []plugin.Field{
		{Key: "cascade", Label: "Also drop the objects that depend on it", Type: plugin.FieldToggle, Help: "Without it, the drop fails while anything uses the extension."},
	}}}}
}

func listExtensions(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT a.name, e.extname IS NOT NULL AS installed,
       e.extversion AS version, a.default_version AS available,
       n.nspname AS schema, a.comment,
       e.extname IS NOT NULL AND e.extversion IS DISTINCT FROM a.default_version AS upgradable
FROM pg_available_extensions a
LEFT JOIN pg_extension e ON e.extname = a.name
LEFT JOIN pg_namespace n ON n.oid = e.extnamespace
WHERE NOT ($1 AND e.extname IS NOT NULL)
ORDER BY e.extname IS NULL, a.name`, []any{rc.ParamOrQuery("available") == "1"})
	if err != nil {
		return nil, err
	}
	return plugin.PageRows(rc, rows)
}

type extensionCreateRequest struct {
	Name    string `json:"name" validate:"required"`
	Schema  string `json:"schema"`
	Cascade bool   `json:"cascade"`
}

func createExtensionSQL(req extensionCreateRequest) (string, error) {
	name, err := pgIdent.Existing(req.Name)
	if err != nil {
		return "", err
	}
	stmt := "CREATE EXTENSION " + sqldb.QuoteIdent(name)
	if strings.TrimSpace(req.Schema) != "" {
		schema, err := pgIdent.Existing(req.Schema)
		if err != nil {
			return "", err
		}
		stmt += " WITH SCHEMA " + sqldb.QuoteIdent(schema)
	}
	if req.Cascade {
		stmt += " CASCADE"
	}
	return stmt, nil
}

func createExtension(rc *plugin.RequestContext) (any, error) {
	var req extensionCreateRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	stmt, err := createExtensionSQL(req)
	if err != nil {
		return nil, err
	}
	return execDDL(rc, stmt)
}

func updateExtension(rc *plugin.RequestContext) (any, error) {
	name, err := pgIdent.Existing(rc.Param("name"))
	if err != nil {
		return nil, err
	}
	return execDDL(rc, "ALTER EXTENSION "+sqldb.QuoteIdent(name)+" UPDATE")
}

func dropExtensionSQL(name string, cascade bool) (string, error) {
	ident, err := pgIdent.Existing(name)
	if err != nil {
		return "", err
	}
	stmt := "DROP EXTENSION " + sqldb.QuoteIdent(ident)
	if cascade {
		stmt += " CASCADE"
	}
	return stmt, nil
}

func dropExtension(rc *plugin.RequestContext) (any, error) {
	var req struct {
		Cascade bool `json:"cascade"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	stmt, err := dropExtensionSQL(rc.Param("name"), req.Cascade)
	if err != nil {
		return nil, err
	}
	return execDDL(rc, stmt)
}
