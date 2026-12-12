package mysql

import (
	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func databaseCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Database", Fields: []plugin.Field{
		{Key: "name", Label: "Database name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		{Key: "charset", Label: "Charset", Type: plugin.FieldAutocomplete, Default: "utf8mb4", Options: mysqlCharsetOptions()},
		{Key: "collation", Label: "Collation", Type: plugin.FieldAutocomplete, Options: mysqlCollationOptions()},
		{Key: "if_not_exists", Label: "If not exists", Type: plugin.FieldToggle, Default: true},
	}}}}
}

func tableCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Table", Fields: []plugin.Field{
		{Key: "name", Label: "Table name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		sqldb.ColumnsArrayField(sqldb.ColumnsField{TypePlaceholder: "bigint unsigned auto_increment", TypeSuggestions: mysqlColumnTypeSuggestions(), Default: true, Primary: true, Unique: true}),
		{Key: "if_not_exists", Label: "If not exists", Type: plugin.FieldToggle, Default: true},
		{Key: "engine", Label: "Engine", Type: plugin.FieldAutocomplete, Default: "InnoDB", Options: mysqlEngineOptions()},
	}}}}
}

func columnAddSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Column", Fields: []plugin.Field{
		{Key: "name", Label: "Column name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		mysqlColumnTypeField("Type", "varchar(255)"),
		{Key: "nullable", Label: "Nullable", Type: plugin.FieldToggle, Default: true},
		{Key: "default", Label: "Default expression", Type: plugin.FieldText},
	}}}}
}

func indexCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Index", Fields: []plugin.Field{
		{Key: "name", Label: "Index name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		{Key: "columns", Label: "Columns", Type: plugin.FieldMultiSelect, Required: true, OptionsSource: &plugin.DataSource{RouteID: "mysql.table.columns", Params: tableParams()}},
		{Key: "type", Label: "Type", Type: plugin.FieldSelect, Default: "BTREE", Options: mysqlIndexTypeOptions()},
		{Key: "unique", Label: "Unique", Type: plugin.FieldToggle},
	}}}}
}

func tableRenameSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Rename", Fields: []plugin.Field{
		{Key: "name", Label: "New table name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
	}}}}
}

func columnAlterSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Column", Fields: []plugin.Field{
		{Key: "new_name", Label: "Rename to", Type: plugin.FieldText, Help: "Leave blank to keep the current name.", Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		mysqlColumnTypeField("Type", "varchar(255)"),
		{Key: "nullable", Label: "Nullable", Type: plugin.FieldToggle, Default: true},
		{Key: "default", Label: "Default expression", Type: plugin.FieldText},
	}}}}
}

func mysqlColumnTypeField(label string, defaultValue string) plugin.Field {
	return plugin.Field{
		Key:         "type",
		Label:       label,
		Type:        plugin.FieldAutocomplete,
		Required:    true,
		Default:     defaultValue,
		Placeholder: defaultValue,
		Options:     stringOptions(mysqlColumnTypeSuggestions()),
	}
}

func mysqlColumnTypeSuggestions() []string {
	return []string{
		"int", "bigint", "bigint unsigned auto_increment", "tinyint", "smallint",
		"decimal(10,2)", "float", "double", "boolean", "varchar(255)", "char(1)",
		"text", "mediumtext", "longtext", "date", "datetime", "timestamp", "time",
		"json", "blob",
	}
}

func mysqlCharsetOptions() []plugin.Option {
	return stringOptions([]string{"utf8mb4", "utf8", "latin1", "ascii", "binary"})
}

func mysqlCollationOptions() []plugin.Option {
	return stringOptions([]string{"utf8mb4_0900_ai_ci", "utf8mb4_unicode_ci", "utf8mb4_bin", "utf8_general_ci", "latin1_swedish_ci"})
}

func mysqlEngineOptions() []plugin.Option {
	return stringOptions([]string{"InnoDB", "MyISAM", "MEMORY", "CSV", "ARCHIVE"})
}

func stringOptions(values []string) []plugin.Option {
	options := make([]plugin.Option, 0, len(values))
	for _, value := range values {
		options = append(options, plugin.Option{Label: value, Value: value})
	}
	return options
}

func constraintAddSchema() *plugin.Schema {
	fkOnly := &plugin.Condition{AllOf: []plugin.Rule{{Field: "kind", Op: plugin.OpEq, Value: "FOREIGN KEY"}}}
	checkOnly := &plugin.Condition{AllOf: []plugin.Rule{{Field: "kind", Op: plugin.OpEq, Value: "CHECK"}}}
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Constraint", Fields: []plugin.Field{
		{Key: "kind", Label: "Type", Type: plugin.FieldSelect, Required: true, Default: "PRIMARY KEY", Options: []plugin.Option{
			{Label: "Primary key", Value: "PRIMARY KEY"},
			{Label: "Unique", Value: "UNIQUE"},
			{Label: "Foreign key", Value: "FOREIGN KEY"},
			{Label: "Check", Value: "CHECK"},
		}},
		{Key: "name", Label: "Constraint name", Type: plugin.FieldText, Help: "Required for unique, foreign key, and check; ignored for primary key.", Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}},
		{Key: "columns", Label: "Columns", Type: plugin.FieldMultiSelect, OptionsSource: &plugin.DataSource{RouteID: "mysql.table.columns", Params: tableParams()}, Help: "Constrained columns (primary/unique/foreign key)."},
		{Key: "ref_database", Label: "Referenced database", Type: plugin.FieldAutocomplete, Help: "Foreign key only; defaults to this database.", OptionsSource: &plugin.DataSource{RouteID: "mysql.databases.list"}, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}, VisibleWhen: fkOnly},
		{Key: "ref_table", Label: "Referenced table", Type: plugin.FieldAutocomplete, Help: "Foreign key only.", OptionsSource: &plugin.DataSource{RouteID: "mysql.tables.list", Params: map[string]string{"database": "${resource.namespace}"}}, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: sqldb.IdentifierPattern}}, VisibleWhen: fkOnly},
		{Key: "ref_columns", Label: "Referenced columns", Type: plugin.FieldText, Help: "Foreign key only; comma-separated, matching the column order.", VisibleWhen: fkOnly},
		{Key: "on_delete", Label: "On delete", Type: plugin.FieldSelect, Options: mysqlForeignKeyActionOptions(), VisibleWhen: fkOnly},
		{Key: "on_update", Label: "On update", Type: plugin.FieldSelect, Options: mysqlForeignKeyActionOptions(), VisibleWhen: fkOnly},
		{Key: "expression", Label: "Check expression", Type: plugin.FieldText, Help: "Check only, e.g. price > 0.", VisibleWhen: checkOnly},
	}}}}
}

func mysqlIndexTypeOptions() []plugin.Option {
	return stringOptions([]string{"BTREE", "HASH"})
}

func mysqlForeignKeyActionOptions() []plugin.Option {
	return stringOptions([]string{"RESTRICT", "CASCADE", "SET NULL", "NO ACTION"})
}

func userCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "User", Fields: []plugin.Field{
		{Key: "username", Label: "Username", Type: plugin.FieldText, Required: true},
		{Key: "host", Label: "Host", Type: plugin.FieldText, Default: "%", Help: "Host the account connects from; '%' matches any host."},
		{Key: "password", Label: "Password", Type: plugin.FieldPassword},
	}}}}
}

func userGrantSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Grant", Fields: []plugin.Field{
		{Key: "privileges", Label: "Privileges", Type: plugin.FieldMultiSelect, Required: true, Options: grantPrivilegeOptions()},
		{Key: "scope", Label: "Scope", Type: plugin.FieldText, Default: "*.*", Help: "Privilege level: *.* (global), db.* (database), or db.table."},
	}}}}
}

func grantPrivilegeOptions() []plugin.Option {
	opts := make([]plugin.Option, 0, len(grantPrivilegeAllowlist))
	for _, p := range grantPrivilegeAllowlist {
		opts = append(opts, plugin.Option{Label: p, Value: p})
	}
	return opts
}
