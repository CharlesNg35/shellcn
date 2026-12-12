package mysql

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func createDatabase(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var req struct {
		Name        string `json:"name" validate:"required"`
		Charset     string `json:"charset"`
		Collation   string `json:"collation"`
		IfNotExists bool   `json:"if_not_exists"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(req.Name)
	if err != nil {
		return nil, err
	}
	prefix := "CREATE DATABASE "
	if req.IfNotExists {
		prefix += "IF NOT EXISTS "
	}
	stmt := prefix + quoteIdent(name)
	if charset := strings.TrimSpace(req.Charset); charset != "" {
		if _, err := sqldb.SafeIdentifier(charset); err != nil {
			return nil, err
		}
		stmt += " CHARACTER SET " + charset
	}
	if collation := strings.TrimSpace(req.Collation); collation != "" {
		if _, err := sqldb.SafeIdentifier(collation); err != nil {
			return nil, err
		}
		stmt += " COLLATE " + collation
	}
	if _, err := s.db.ExecContext(rc.Ctx, stmt); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func createTable(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, err := sqldb.SafeIdentifier(rc.Param("database"))
	if err != nil {
		return nil, err
	}
	var req struct {
		Name        string `json:"name" validate:"required"`
		Columns     any    `json:"columns" validate:"required"`
		IfNotExists bool   `json:"if_not_exists"`
		Engine      string `json:"engine"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	table, err := sqldb.SafeIdentifier(req.Name)
	if err != nil {
		return nil, err
	}
	columns, err := parseDDLColumns(req.Columns)
	if err != nil {
		return nil, err
	}
	engine := strings.TrimSpace(req.Engine)
	if engine == "" {
		engine = "InnoDB"
	}
	if !sqldb.SafeType(engine) {
		return nil, fmt.Errorf("%w: unsafe table engine", plugin.ErrInvalidInput)
	}
	prefix := "CREATE TABLE "
	if req.IfNotExists {
		prefix += "IF NOT EXISTS "
	}
	sqlText := prefix + qualified(database, table) + " (" + strings.Join(columns, ", ") + ") ENGINE=" + engine
	if _, err := s.db.ExecContext(rc.Ctx, sqlText); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func addColumn(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Name     string `json:"name" validate:"required"`
		Type     string `json:"type" validate:"required"`
		Nullable bool   `json:"nullable"`
		Default  string `json:"default"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	column, err := ddlColumn(sqldb.ColumnSpec{Name: req.Name, Type: req.Type, Nullable: req.Nullable, Default: req.Default})
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, "ALTER TABLE "+qualified(database, table)+" ADD COLUMN "+column); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropColumn(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	column, err := sqldb.SafeIdentifier(rc.Param("name"))
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, "ALTER TABLE "+qualified(database, table)+" DROP COLUMN "+quoteIdent(column)); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func alterColumn(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	column, err := sqldb.SafeIdentifier(rc.Param("name"))
	if err != nil {
		return nil, err
	}
	var req struct {
		NewName  string `json:"new_name"`
		Type     string `json:"type" validate:"required"`
		Nullable bool   `json:"nullable"`
		Default  string `json:"default"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	stmt, err := alterColumnSQL(qualified(database, table), column, req.NewName, sqldb.ColumnSpec{Type: req.Type, Nullable: req.Nullable, Default: req.Default})
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, stmt); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

// alterColumnSQL builds an ALTER TABLE that changes a column's definition. When a
// new name is supplied it uses CHANGE COLUMN (old new ...); otherwise MODIFY
// COLUMN (no rename). The definition reuses ddlColumn's safe quoting/validation.
func alterColumnSQL(qualifiedTable, column, newName string, spec sqldb.ColumnSpec) (string, error) {
	target := column
	verb := "MODIFY"
	if trimmed := strings.TrimSpace(newName); trimmed != "" && trimmed != column {
		renamed, err := sqldb.SafeIdentifier(trimmed)
		if err != nil {
			return "", err
		}
		target = renamed
		verb = "CHANGE"
	}
	spec.Name = target
	definition, err := ddlColumn(spec)
	if err != nil {
		return "", err
	}
	if verb == "CHANGE" {
		return "ALTER TABLE " + qualifiedTable + " CHANGE COLUMN " + quoteIdent(column) + " " + definition, nil
	}
	return "ALTER TABLE " + qualifiedTable + " MODIFY COLUMN " + definition, nil
}

func renameTable(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Name string `json:"name" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	target, err := sqldb.SafeIdentifier(req.Name)
	if err != nil {
		return nil, err
	}
	stmt := "RENAME TABLE " + qualified(database, table) + " TO " + qualified(database, target)
	if _, err := s.db.ExecContext(rc.Ctx, stmt); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func addConstraint(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req constraintAddRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	clause, err := constraintAddClause(database, req)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, "ALTER TABLE "+qualified(database, table)+" ADD "+clause); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

type constraintAddRequest struct {
	Kind        string `json:"kind" validate:"required"`
	Name        string `json:"name"`
	Columns     any    `json:"columns"`
	RefDatabase string `json:"ref_database"`
	RefTable    string `json:"ref_table"`
	RefColumns  string `json:"ref_columns"`
	OnDelete    string `json:"on_delete"`
	OnUpdate    string `json:"on_update"`
	Expression  string `json:"expression"`
}

// constraintAddClause builds the ADD ... fragment of ALTER TABLE for each MySQL
// constraint kind. PRIMARY KEY is unnamed (MySQL ignores constraint names on it);
// UNIQUE/FOREIGN KEY/CHECK carry a name. CHECK requires MySQL 8.0.16+ / MariaDB.
func constraintAddClause(defaultDatabase string, req constraintAddRequest) (string, error) {
	kind := strings.ToUpper(strings.TrimSpace(req.Kind))
	named := ""
	if name := strings.TrimSpace(req.Name); name != "" {
		safe, err := sqldb.SafeIdentifier(name)
		if err != nil {
			return "", err
		}
		named = "CONSTRAINT " + quoteIdent(safe) + " "
	}
	switch kind {
	case "PRIMARY KEY":
		cols, err := sqldb.IdentifierListValue(req.Columns, quoteIdent)
		if err != nil {
			return "", err
		}
		return "PRIMARY KEY (" + strings.Join(cols, ", ") + ")", nil
	case "UNIQUE":
		cols, err := sqldb.IdentifierListValue(req.Columns, quoteIdent)
		if err != nil {
			return "", err
		}
		return named + "UNIQUE (" + strings.Join(cols, ", ") + ")", nil
	case "FOREIGN KEY":
		cols, err := sqldb.IdentifierListValue(req.Columns, quoteIdent)
		if err != nil {
			return "", err
		}
		refTable, err := sqldb.SafeIdentifier(req.RefTable)
		if err != nil {
			return "", fmt.Errorf("%w: a referenced table is required for a foreign key", plugin.ErrInvalidInput)
		}
		refDatabase := strings.TrimSpace(req.RefDatabase)
		if refDatabase == "" {
			refDatabase = defaultDatabase
		}
		refDatabaseSafe, err := sqldb.SafeIdentifier(refDatabase)
		if err != nil {
			return "", err
		}
		refCols, err := sqldb.IdentifierList(req.RefColumns, quoteIdent)
		if err != nil {
			return "", err
		}
		clause := named + "FOREIGN KEY (" + strings.Join(cols, ", ") + ") REFERENCES " + qualified(refDatabaseSafe, refTable) + " (" + strings.Join(refCols, ", ") + ")"
		if onDelete := strings.ToUpper(strings.TrimSpace(req.OnDelete)); onDelete != "" {
			if !mysqlForeignKeyActionAllowed(onDelete) {
				return "", fmt.Errorf("%w: unsupported ON DELETE action", plugin.ErrInvalidInput)
			}
			clause += " ON DELETE " + onDelete
		}
		if onUpdate := strings.ToUpper(strings.TrimSpace(req.OnUpdate)); onUpdate != "" {
			if !mysqlForeignKeyActionAllowed(onUpdate) {
				return "", fmt.Errorf("%w: unsupported ON UPDATE action", plugin.ErrInvalidInput)
			}
			clause += " ON UPDATE " + onUpdate
		}
		return clause, nil
	case "CHECK":
		expr := strings.TrimSpace(req.Expression)
		if expr == "" || !sqldb.SafeDefault(expr) {
			return "", fmt.Errorf("%w: a safe check expression is required", plugin.ErrInvalidInput)
		}
		return named + "CHECK (" + expr + ")", nil
	default:
		return "", fmt.Errorf("%w: unsupported constraint type %q", plugin.ErrInvalidInput, req.Kind)
	}
}

func mysqlForeignKeyActionAllowed(action string) bool {
	switch action {
	case "RESTRICT", "CASCADE", "SET NULL", "NO ACTION":
		return true
	default:
		return false
	}
}

func dropConstraint(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(rc.Param("name"))
	if err != nil {
		return nil, err
	}
	clause, err := constraintDropClause(rc.Param("type"), name)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, "ALTER TABLE "+qualified(database, table)+" "+clause); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

// constraintDropClause maps a constraint type to MySQL's type-specific DROP
// syntax: PRIMARY KEY has no name; FOREIGN KEY and CHECK drop by name; a UNIQUE
// constraint is backed by an index, so it drops via DROP INDEX.
func constraintDropClause(constraintType, name string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(constraintType)) {
	case "PRIMARY KEY", "PRIMARY":
		return "DROP PRIMARY KEY", nil
	case "FOREIGN KEY":
		return "DROP FOREIGN KEY " + quoteIdent(name), nil
	case "CHECK":
		return "DROP CHECK " + quoteIdent(name), nil
	case "UNIQUE":
		return "DROP INDEX " + quoteIdent(name), nil
	default:
		return "", fmt.Errorf("%w: unsupported constraint type %q", plugin.ErrInvalidInput, constraintType)
	}
}

func dropDatabase(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(rc.Param("database"))
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, "DROP DATABASE "+quoteIdent(name)); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func createIndex(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Name    string `json:"name" validate:"required"`
		Columns any    `json:"columns" validate:"required"`
		Type    string `json:"type"`
		Unique  bool   `json:"unique"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(req.Name)
	if err != nil {
		return nil, err
	}
	cols, err := sqldb.IdentifierListValue(req.Columns, quoteIdent)
	if err != nil {
		return nil, err
	}
	unique := ""
	if req.Unique {
		unique = "UNIQUE "
	}
	stmt := "CREATE " + unique + "INDEX " + quoteIdent(name) + " ON " + qualified(database, table) + " (" + strings.Join(cols, ", ") + ")"
	if indexType := strings.ToUpper(strings.TrimSpace(req.Type)); indexType != "" {
		if indexType != "BTREE" && indexType != "HASH" {
			return nil, fmt.Errorf("%w: unsupported index type", plugin.ErrInvalidInput)
		}
		stmt += " USING " + indexType
	}
	if _, err := s.db.ExecContext(rc.Ctx, stmt); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropIndex(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(rc.Param("name"))
	if err != nil {
		return nil, err
	}
	// MySQL drops indexes relative to their table: DROP INDEX name ON db.table.
	if _, err := s.db.ExecContext(rc.Ctx, "DROP INDEX "+quoteIdent(name)+" ON "+qualified(database, table)); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func truncateTable(rc *plugin.RequestContext) (any, error) {
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	return execDDL(rc, "TRUNCATE TABLE "+qualified(database, table))
}

func dropTable(rc *plugin.RequestContext) (any, error) {
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	return execDDL(rc, "DROP TABLE "+qualified(database, table))
}

func dropView(rc *plugin.RequestContext) (any, error) {
	database, err := sqldb.SafeIdentifier(rc.Param("database"))
	if err != nil {
		return nil, err
	}
	view, err := sqldb.SafeIdentifier(rc.Param("view"))
	if err != nil {
		return nil, err
	}
	return execDDL(rc, "DROP VIEW "+qualified(database, view))
}

func execDDL(rc *plugin.RequestContext, sqlText string) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, sqlText); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func parseDDLColumns(value any) ([]string, error) {
	raw, err := sqldb.NormalizeJSONValue(value)
	if err != nil {
		return nil, err
	}
	var specs []sqldb.ColumnSpec
	if err := json.Unmarshal(raw, &specs); err != nil || len(specs) == 0 {
		return nil, fmt.Errorf("%w: columns must be a non-empty JSON array", plugin.ErrInvalidInput)
	}
	out := make([]string, 0, len(specs))
	for _, spec := range specs {
		col, err := ddlColumn(spec)
		if err != nil {
			return nil, err
		}
		out = append(out, col)
	}
	return out, nil
}

func ddlColumn(spec sqldb.ColumnSpec) (string, error) {
	name, err := sqldb.SafeIdentifier(spec.Name)
	if err != nil {
		return "", err
	}
	dataType := strings.TrimSpace(spec.Type)
	if !sqldb.SafeType(dataType) {
		return "", fmt.Errorf("%w: unsafe column type", plugin.ErrInvalidInput)
	}
	parts := []string{quoteIdent(name), dataType}
	if !spec.Nullable || spec.Primary {
		parts = append(parts, "NOT NULL")
	}
	if strings.TrimSpace(spec.Default) != "" {
		if !sqldb.SafeDefault(spec.Default) {
			return "", fmt.Errorf("%w: unsafe default expression", plugin.ErrInvalidInput)
		}
		parts = append(parts, "DEFAULT "+strings.TrimSpace(spec.Default))
	}
	if spec.Primary {
		parts = append(parts, "PRIMARY KEY")
	}
	if spec.Unique {
		parts = append(parts, "UNIQUE")
	}
	return strings.Join(parts, " "), nil
}
