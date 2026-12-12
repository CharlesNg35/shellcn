package postgresql

import (
	"fmt"
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func createDatabase(rc *plugin.RequestContext) (any, error) {
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	pool, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	var req struct {
		Name  string `json:"name" validate:"required"`
		Owner string `json:"owner"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(req.Name)
	if err != nil {
		return nil, err
	}
	stmt := "CREATE DATABASE " + sqldb.QuoteIdent(name)
	if owner := strings.TrimSpace(req.Owner); owner != "" {
		ownerID, err := sqldb.SafeIdentifier(owner)
		if err != nil {
			return nil, err
		}
		stmt += " OWNER " + sqldb.QuoteIdent(ownerID)
	}
	if _, err := pool.Exec(rc.Ctx, stmt); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropDatabase(rc *plugin.RequestContext) (any, error) {
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(paramOf(rc, "database"))
	if err != nil {
		return nil, err
	}
	if name == s.baseDB {
		return nil, fmt.Errorf("%w: cannot drop the connected database", plugin.ErrForbidden)
	}
	// Close any pool we opened while browsing the target; an open connection to
	// it makes PostgreSQL reject DROP DATABASE as "in use".
	s.closePool(name)
	pool, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, "DROP DATABASE "+sqldb.QuoteIdent(name)); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func createTable(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var req struct {
		Schema      string `json:"schema"`
		Name        string `json:"name" validate:"required"`
		Columns     any    `json:"columns" validate:"required"`
		IfNotExists bool   `json:"if_not_exists"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	// Schema comes from the path when creating within a schema, else from the
	// body (database-level create, where the form picks the schema).
	schemaName := paramOf(rc, "schema")
	if schemaName == "" {
		schemaName = req.Schema
	}
	schema, err := sqldb.SafeIdentifier(schemaName)
	if err != nil {
		return nil, err
	}
	table, err := sqldb.SafeIdentifier(req.Name)
	if err != nil {
		return nil, err
	}
	columns, err := sqldb.ParseDDLColumns(req.Columns)
	if err != nil {
		return nil, err
	}
	prefix := "CREATE TABLE "
	if req.IfNotExists {
		prefix += "IF NOT EXISTS "
	}
	sqlText := prefix + sqldb.Qualified(schema, table) + " (" + strings.Join(columns, ", ") + ")"
	if _, err := pool.Exec(rc.Ctx, sqlText); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func addColumn(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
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
	column, err := sqldb.DDLColumn(sqldb.ColumnSpec{Name: req.Name, Type: req.Type, Nullable: req.Nullable, Default: req.Default})
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, "ALTER TABLE "+sqldb.Qualified(schema, table)+" ADD COLUMN "+column); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropColumn(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	column, err := sqldb.SafeIdentifier(rc.Param("name"))
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, "ALTER TABLE "+sqldb.Qualified(schema, table)+" DROP COLUMN "+sqldb.QuoteIdent(column)); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func renameColumn(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		NewName string `json:"newName" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	stmt, err := renameColumnSQL(schema, table, rc.Param("name"), req.NewName)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, stmt); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func alterColumn(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Type  string `json:"type" validate:"required"`
		Using string `json:"using"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	stmt, err := alterColumnTypeSQL(schema, table, rc.Param("name"), req.Type, req.Using)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, stmt); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func renameTable(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		NewName string `json:"newName" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	stmt, err := renameTableSQL(schema, table, req.NewName)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, stmt); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func addConstraint(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req constraintRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	stmt, err := addConstraintSQL(schema, table, req)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, stmt); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropConstraint(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	stmt, err := dropConstraintSQL(schema, table, rc.Param("name"))
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, stmt); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func createIndex(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Name    string `json:"name" validate:"required"`
		Columns any    `json:"columns" validate:"required"`
		Unique  bool   `json:"unique"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(req.Name)
	if err != nil {
		return nil, err
	}
	cols, err := sqldb.IdentifierListValue(req.Columns, sqldb.QuoteIdent)
	if err != nil {
		return nil, err
	}
	unique := ""
	if req.Unique {
		unique = "UNIQUE "
	}
	stmt := "CREATE " + unique + "INDEX " + sqldb.QuoteIdent(name) + " ON " + sqldb.Qualified(schema, table) + " (" + strings.Join(cols, ", ") + ")"
	if _, err := pool.Exec(rc.Ctx, stmt); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropIndex(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	schema, _, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	name, err := sqldb.SafeIdentifier(rc.Param("name"))
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, "DROP INDEX "+sqldb.Qualified(schema, name)); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func truncateTable(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	return execDDL(rc, "TRUNCATE TABLE "+sqldb.Qualified(schema, table))
}

func dropTable(rc *plugin.RequestContext) (any, error) {
	schema, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	return execDDL(rc, "DROP TABLE "+sqldb.Qualified(schema, table))
}

func dropView(rc *plugin.RequestContext) (any, error) {
	schema, err := sqldb.SafeIdentifier(paramOf(rc, "schema"))
	if err != nil {
		return nil, err
	}
	view, err := sqldb.SafeIdentifier(paramOf(rc, "view"))
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	// Regular and materialized views are listed together but dropped with
	// different statements, so resolve the relkind first.
	var relkind string
	if err := pool.QueryRow(rc.Ctx, `SELECT c.relkind::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = $1 AND c.relname = $2`, schema, view).Scan(&relkind); err != nil {
		return nil, pgErr(err)
	}
	stmt := "DROP VIEW " + sqldb.Qualified(schema, view)
	if relkind == "m" {
		stmt = "DROP MATERIALIZED VIEW " + sqldb.Qualified(schema, view)
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, stmt); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}

func execDDL(rc *plugin.RequestContext, sqlText string) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	if _, err := pool.Exec(rc.Ctx, sqlText); err != nil {
		return nil, pgErr(err)
	}
	return actionResult{OK: true}, nil
}
