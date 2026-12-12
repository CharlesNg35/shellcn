package postgresql

import (
	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func databaseCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Database", Fields: []plugin.Field{
		{Key: "name", Label: "Database name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		{Key: "owner", Label: "Owner", Type: plugin.FieldText, Help: "Optional role that owns the new database."},
	}}}}
}

func schemaCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Schema", Fields: []plugin.Field{
		{Key: "name", Label: "Schema name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
	}}}}
}

func tableCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Table", Fields: []plugin.Field{
		{Key: "name", Label: "Table name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		sqldb.ColumnsArrayField(sqldb.ColumnsField{TypePlaceholder: "bigserial", TypeSuggestions: postgresqlColumnTypeSuggestions(), Default: true, Primary: true, Unique: true}),
		{Key: "if_not_exists", Label: "If not exists", Type: plugin.FieldToggle, Default: true},
	}}}}
}

// tableCreateInDatabaseSchema is the create-table form for the database-level
// table list: a Schema picker (the database's schemas) plus the table fields.
func tableCreateInDatabaseSchema() *plugin.Schema {
	fields := append([]plugin.Field{
		{Key: "schema", Label: "Schema", Type: plugin.FieldSelect, Required: true, OptionsSource: &plugin.DataSource{RouteID: "postgresql.schemas.list", Params: map[string]string{"database": "${resource.uid}"}}},
	}, tableCreateSchema().Groups[0].Fields...)
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Table", Fields: fields}}}
}

func columnAddSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Column", Fields: []plugin.Field{
		{Key: "name", Label: "Column name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		postgresqlColumnTypeField("Type", "text"),
		{Key: "nullable", Label: "Nullable", Type: plugin.FieldToggle, Default: true},
		{Key: "default", Label: "Default expression", Type: plugin.FieldText},
	}}}}
}

func columnRenameSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Rename column", Fields: []plugin.Field{
		{Key: "newName", Label: "New name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
	}}}}
}

func columnAlterSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Change type", Fields: []plugin.Field{
		postgresqlColumnTypeField("New type", "text"),
		{Key: "using", Label: "USING expression", Type: plugin.FieldText, Help: "Optional cast expression, e.g. column::integer."},
	}}}}
}

func postgresqlColumnTypeField(label string, defaultValue string) plugin.Field {
	return plugin.Field{
		Key:         "type",
		Label:       label,
		Type:        plugin.FieldAutocomplete,
		Required:    true,
		Default:     defaultValue,
		Placeholder: defaultValue,
		Options:     postgresqlColumnTypeOptions(),
	}
}

func postgresqlColumnTypeSuggestions() []string {
	return []string{
		"bigint", "bigserial", "integer", "serial", "smallint", "boolean", "text",
		"varchar(255)", "char(1)", "numeric(10,2)", "real", "double precision",
		"date", "timestamptz", "timestamp", "time", "uuid", "jsonb", "json",
		"bytea", "inet",
	}
}

func postgresqlColumnTypeOptions() []plugin.Option {
	values := postgresqlColumnTypeSuggestions()
	options := make([]plugin.Option, 0, len(values))
	for _, value := range values {
		options = append(options, plugin.Option{Label: value, Value: value})
	}
	return options
}

func tableRenameSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Rename table", Fields: []plugin.Field{
		{Key: "newName", Label: "New name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
	}}}}
}

func constraintAddSchema() *plugin.Schema {
	fkOnly := &plugin.Condition{AllOf: []plugin.Rule{{Field: "type", Op: plugin.OpEq, Value: constraintForeignKey}}}
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Constraint", Fields: []plugin.Field{
		{Key: "name", Label: "Constraint name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		{Key: "type", Label: "Type", Type: plugin.FieldSelect, Required: true, Default: constraintPrimaryKey, Options: []plugin.Option{
			{Label: "Primary key", Value: constraintPrimaryKey},
			{Label: "Unique", Value: constraintUnique},
			{Label: "Check", Value: constraintCheck},
			{Label: "Foreign key", Value: constraintForeignKey},
		}},
		{Key: "columns", Label: "Columns", Type: plugin.FieldMultiSelect, OptionsSource: &plugin.DataSource{RouteID: "postgresql.table.columns", Params: tableParams()}, Help: "Columns for primary key, unique, or the referencing side of a foreign key.", VisibleWhen: &plugin.Condition{AnyOf: []plugin.Rule{
			{Field: "type", Op: plugin.OpIn, Value: []any{constraintPrimaryKey, constraintUnique, constraintForeignKey}},
		}}},
		{Key: "check", Label: "Check expression", Type: plugin.FieldText, Help: "Boolean expression, e.g. price > 0.", VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "type", Op: plugin.OpEq, Value: constraintCheck}}}},
		{Key: "refTable", Label: "Referenced table", Type: plugin.FieldAutocomplete, Help: "Target table for a foreign key; schema-qualified values are accepted.", OptionsSource: &plugin.DataSource{RouteID: "postgresql.tables.list", Params: map[string]string{"database": "${resource.scope}"}}, VisibleWhen: fkOnly},
		{Key: "refColumns", Label: "Referenced columns", Type: plugin.FieldText, Help: "Comma-separated columns on the referenced table, in matching order.", VisibleWhen: fkOnly},
		{Key: "onDelete", Label: "On delete", Type: plugin.FieldSelect, Options: []plugin.Option{
			{Label: "No action", Value: "NO ACTION"},
			{Label: "Restrict", Value: "RESTRICT"},
			{Label: "Cascade", Value: "CASCADE"},
			{Label: "Set null", Value: "SET NULL"},
			{Label: "Set default", Value: "SET DEFAULT"},
		}, VisibleWhen: fkOnly},
		{Key: "onUpdate", Label: "On update", Type: plugin.FieldSelect, Options: foreignKeyActionOptions(), VisibleWhen: fkOnly},
	}}}}
}

func foreignKeyActionOptions() []plugin.Option {
	return []plugin.Option{
		{Label: "No action", Value: "NO ACTION"},
		{Label: "Restrict", Value: "RESTRICT"},
		{Label: "Cascade", Value: "CASCADE"},
		{Label: "Set null", Value: "SET NULL"},
		{Label: "Set default", Value: "SET DEFAULT"},
	}
}

func indexCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Index", Fields: []plugin.Field{
		{Key: "name", Label: "Index name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		{Key: "columns", Label: "Columns", Type: plugin.FieldMultiSelect, Required: true, OptionsSource: &plugin.DataSource{RouteID: "postgresql.table.columns", Params: tableParams()}},
		{Key: "unique", Label: "Unique", Type: plugin.FieldToggle},
	}}}}
}

func createSchema(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var req struct {
		Name string `json:"name" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(req.Name)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, "CREATE SCHEMA IF NOT EXISTS "+sqldb.QuoteIdent(name)); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropSchema(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(paramOf(rc, "schema"))
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, "DROP SCHEMA "+sqldb.QuoteIdent(name)); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}
