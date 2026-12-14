package postgresql

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func triggerRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "postgresql.table.triggers", Method: plugin.MethodGet, Path: "/tables/{schema}/{table}/triggers", Permission: "postgresql.tables.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.table.triggers", Handle: listTriggers},
		{ID: "postgresql.trigger.functions", Method: plugin.MethodGet, Path: "/trigger-functions", Permission: "postgresql.functions.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.trigger.functions", Handle: listTriggerFunctions},
		{ID: "postgresql.trigger.create", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/triggers", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.trigger.create", Input: triggerCreateSchema(), Handle: createTrigger},
		{ID: "postgresql.trigger.enable", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/triggers/{name}/enable", Permission: "postgresql.tables.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.trigger.enable", Handle: enableTrigger},
		{ID: "postgresql.trigger.disable", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/triggers/{name}/disable", Permission: "postgresql.tables.write", Risk: plugin.RiskDestructive, AuditEvent: "postgresql.trigger.disable", Handle: disableTrigger},
		{ID: "postgresql.trigger.drop", Method: plugin.MethodPost, Path: "/tables/{schema}/{table}/triggers/{name}/drop", Permission: "postgresql.tables.write", Risk: plugin.RiskDestructive, AuditEvent: "postgresql.trigger.drop", Handle: dropTrigger},
	}
}

func triggerActions() []plugin.Action {
	row := map[string]string{"database": "${panel.scope}", "schema": "${record.schema}", "table": "${record.table}", "name": "${record.name}"}
	noun := &plugin.Noun{One: "trigger", Other: "triggers"}
	enabled := func(on bool) *plugin.Condition {
		return &plugin.Condition{AllOf: []plugin.Rule{{Field: "enabled", Op: plugin.OpEq, Value: on}}}
	}
	back := &plugin.ActionSuccess{SelectTab: "triggers"}
	return []plugin.Action{
		{ID: "postgresql.trigger.create", Label: "Create trigger", Icon: plugin.Lucide("plus"), RouteID: "postgresql.trigger.create", Params: tableParams(), OnSuccess: back},
		{ID: "postgresql.trigger.enable", Label: "Enable", Icon: plugin.Lucide("play"), RouteID: "postgresql.trigger.enable", Params: row, Target: "${record.name}", Noun: noun, Bulk: true, VisibleWhen: enabled(false), OnSuccess: back},
		{ID: "postgresql.trigger.disable", Label: "Disable", Icon: plugin.Lucide("pause"), RouteID: "postgresql.trigger.disable", Params: row, Target: "${record.name}", Noun: noun, Bulk: true, Confirm: true, ConfirmText: "Writes to the table stop firing it until it is enabled again.", VisibleWhen: enabled(true), OnSuccess: back},
		{ID: "postgresql.trigger.drop", Label: "Drop trigger", Icon: plugin.Lucide("trash"), RouteID: "postgresql.trigger.drop", Params: row, Target: "${record.name}", Noun: noun, Bulk: true, Confirm: true, OnSuccess: back},
	}
}

func triggersTab() plugin.Panel {
	return plugin.Panel{
		Key: "triggers", Label: "Triggers", Icon: plugin.Lucide("zap"), Type: plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: "postgresql.table.triggers", Params: tableParams()},
		Config: plugin.TableConfig{
			Columns:      triggerColumns(),
			ActionIDs:    []string{"postgresql.trigger.create"},
			RowActionIDs: []string{"postgresql.trigger.enable", "postgresql.trigger.disable", "postgresql.trigger.drop"},
			EmptyText:    "No triggers.",
			Exportable:   true,
		},
	}
}

func triggerColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Trigger", Sortable: true, Filterable: true},
		{Key: "timing", Label: "Timing", Sortable: true, Filterable: true},
		{Key: "events", Label: "Events"},
		{Key: "level", Label: "For each"},
		{Key: "function", Label: "Function", Filterable: true},
		{Key: "enabled", Label: "Enabled", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "definition", Label: "Definition"},
	}
}

var (
	triggerTimings = []string{"BEFORE", "AFTER", "INSTEAD OF"}
	triggerEvents  = []string{"INSERT", "UPDATE", "DELETE", "TRUNCATE"}
	triggerLevels  = []string{"ROW", "STATEMENT"}
)

func keywordOptions(values []string) []plugin.Option {
	out := make([]plugin.Option, 0, len(values))
	for _, v := range values {
		out = append(out, plugin.Option{Label: strings.ToUpper(v[:1]) + strings.ToLower(v[1:]), Value: v})
	}
	return out
}

func triggerCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Trigger", Fields: []plugin.Field{
		{Key: "name", Label: "Trigger name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{pgIdent.Validator()}},
		{Key: "timing", Label: "Timing", Type: plugin.FieldSelect, Required: true, Default: "AFTER", Options: keywordOptions(triggerTimings), Help: "Before runs ahead of the write and can change or skip the row; After runs once it is done; Instead of replaces the write and works only on a view."},
		{Key: "events", Label: "Events", Type: plugin.FieldMultiSelect, Required: true, Options: keywordOptions(triggerEvents)},
		{Key: "level", Label: "For each", Type: plugin.FieldSelect, Required: true, Default: "ROW", Options: keywordOptions(triggerLevels)},
		{Key: "function", Label: "Function", Type: plugin.FieldSelect, Required: true, OptionsSource: &plugin.DataSource{RouteID: "postgresql.trigger.functions", Params: map[string]string{"database": "${resource.scope}"}}, OptionValue: "oid", OptionLabel: "name", Help: "A function that returns trigger and takes no arguments."},
		{Key: "when", Label: "Only when", Type: plugin.FieldText, Help: "An optional condition, e.g. NEW.price <> OLD.price."},
	}}}}
}

func listTriggers(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT t.tgname AS name,
       CASE WHEN t.tgtype & 2 <> 0 THEN 'BEFORE' WHEN t.tgtype & 64 <> 0 THEN 'INSTEAD OF' ELSE 'AFTER' END AS timing,
       concat_ws(', ',
         CASE WHEN t.tgtype & 4 <> 0 THEN 'INSERT' END,
         CASE WHEN t.tgtype & 16 <> 0 THEN 'UPDATE' END,
         CASE WHEN t.tgtype & 8 <> 0 THEN 'DELETE' END,
         CASE WHEN t.tgtype & 32 <> 0 THEN 'TRUNCATE' END) AS events,
       CASE WHEN t.tgtype & 1 <> 0 THEN 'ROW' ELSE 'STATEMENT' END AS level,
       pn.nspname || '.' || p.proname AS function,
       t.tgenabled <> 'D' AS enabled,
       pg_get_triggerdef(t.oid, true) AS definition,
       n.nspname AS schema, c.relname AS "table"
FROM pg_trigger t
JOIN pg_class c ON c.oid = t.tgrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_proc p ON p.oid = t.tgfoid
JOIN pg_namespace pn ON pn.oid = p.pronamespace
WHERE n.nspname = $1 AND c.relname = $2 AND NOT t.tgisinternal
ORDER BY t.tgname`, []any{schema, table})
	if err != nil {
		return nil, err
	}
	return plugin.PageRows(rc, rows)
}

func listTriggerFunctions(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT p.oid::text AS oid, n.nspname || '.' || p.proname AS name
FROM pg_proc p
JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE p.prorettype = 'trigger'::regtype AND p.pronargs = 0
  AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
ORDER BY n.nspname, p.proname`, nil)
	if err != nil {
		return nil, err
	}
	return plugin.PageRows(rc, rows)
}

type triggerRequest struct {
	Name     string `json:"name" validate:"required"`
	Timing   string `json:"timing" validate:"required"`
	Events   any    `json:"events" validate:"required"`
	Level    string `json:"level" validate:"required"`
	Function string `json:"function" validate:"required"`
	When     string `json:"when"`
}

// createTriggerSQL builds the statement around a function the caller already
// resolved to its schema and name. The condition is the only free text: it
// may not end the statement or hide anything in a comment.
func createTriggerSQL(schema, table string, req triggerRequest, fnSchema, fnName string) (string, error) {
	name, err := pgIdent.New(req.Name)
	if err != nil {
		return "", err
	}
	if !slices.Contains(triggerTimings, req.Timing) {
		return "", fmt.Errorf("%w: timing must be one of %s", plugin.ErrInvalidInput, strings.Join(triggerTimings, ", "))
	}
	if !slices.Contains(triggerLevels, req.Level) {
		return "", fmt.Errorf("%w: level must be ROW or STATEMENT", plugin.ErrInvalidInput)
	}
	events, err := keywordList(req.Events, triggerEvents)
	if err != nil {
		return "", err
	}
	stmt := "CREATE TRIGGER " + sqldb.QuoteIdent(name) + " " + req.Timing + " " + strings.Join(events, " OR ") +
		" ON " + sqldb.Qualified(schema, table) + " FOR EACH " + req.Level
	if when := strings.TrimSpace(req.When); when != "" {
		if !sqldb.SafeDefault(when) {
			return "", fmt.Errorf("%w: the condition may not contain a semicolon or a comment", plugin.ErrInvalidInput)
		}
		stmt += " WHEN (" + when + ")"
	}
	return stmt + " EXECUTE FUNCTION " + sqldb.Qualified(fnSchema, fnName) + "()", nil
}

func keywordList(raw any, allowed []string) ([]string, error) {
	var items []string
	switch v := raw.(type) {
	case []any:
		for _, item := range v {
			items = append(items, fmt.Sprint(item))
		}
	case []string:
		items = v
	case string:
		items = strings.Split(v, ",")
	}
	var out []string
	for _, item := range items {
		item = strings.ToUpper(strings.TrimSpace(item))
		if item == "" || slices.Contains(out, item) {
			continue
		}
		if !slices.Contains(allowed, item) {
			return nil, fmt.Errorf("%w: %q is not one of %s", plugin.ErrInvalidInput, item, strings.Join(allowed, ", "))
		}
		out = append(out, item)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: choose at least one event", plugin.ErrInvalidInput)
	}
	return out, nil
}

func createTrigger(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req triggerRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	oid, err := strconv.ParseUint(strings.TrimSpace(req.Function), 10, 32)
	if err != nil || oid == 0 {
		return nil, fmt.Errorf("%w: choose a trigger function", plugin.ErrInvalidInput)
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var fnSchema, fnName string
	err = pool.QueryRow(rc.Ctx, `
SELECT n.nspname, p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE p.oid = $1::oid AND p.prorettype = 'trigger'::regtype AND p.pronargs = 0`, oid).Scan(&fnSchema, &fnName)
	if err != nil {
		return nil, fmt.Errorf("%w: the function is not a trigger function that takes no arguments", plugin.ErrInvalidInput)
	}
	stmt, err := createTriggerSQL(schema, table, req, fnSchema, fnName)
	if err != nil {
		return nil, err
	}
	if err := execOne(rc.Ctx, pool, stmt); err != nil {
		return nil, err
	}
	return actionResult{OK: true}, nil
}

func triggerTarget(rc *plugin.RequestContext) (string, string, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return "", "", err
	}
	name, err := pgIdent.Existing(rc.Param("name"))
	if err != nil {
		return "", "", err
	}
	return sqldb.Qualified(schema, table), sqldb.QuoteIdent(name), nil
}

func enableTrigger(rc *plugin.RequestContext) (any, error) {
	table, name, err := triggerTarget(rc)
	if err != nil {
		return nil, err
	}
	return execDDL(rc, "ALTER TABLE "+table+" ENABLE TRIGGER "+name)
}

func disableTrigger(rc *plugin.RequestContext) (any, error) {
	table, name, err := triggerTarget(rc)
	if err != nil {
		return nil, err
	}
	return execDDL(rc, "ALTER TABLE "+table+" DISABLE TRIGGER "+name)
}

func dropTrigger(rc *plugin.RequestContext) (any, error) {
	table, name, err := triggerTarget(rc)
	if err != nil {
		return nil, err
	}
	return execDDL(rc, "DROP TRIGGER "+name+" ON "+table)
}
