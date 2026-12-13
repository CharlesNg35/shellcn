package mysql

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// treeDatabases lists databases as expandable branches; each drills into its
// tables/views via mysql.relations.tree (hierarchical, TablePlus-style).
func treeDatabases(rc *plugin.RequestContext) (any, error) {
	res, err := listDatabases(rc)
	if err != nil {
		return nil, err
	}
	page := res.(plugin.Page[plugin.TableRow])
	nodes := make([]plugin.TreeNode, 0, len(page.Items))
	for _, r := range page.Items {
		name := fmt.Sprint(r["name"])
		nodes = append(nodes, plugin.TreeNode{
			Key:            "db:" + name,
			Label:          name,
			Icon:           plugin.Lucide("database"),
			Ref:            &plugin.ResourceIdentity{Kind: "database", Name: name, UID: name},
			ChildrenSource: &plugin.DataSource{RouteID: "mysql.relations.tree", Params: map[string]string{"database": name}},
		})
	}
	return plugin.Page[plugin.TreeNode]{Items: nodes, NextCursor: page.NextCursor, Total: page.Total}, nil
}

// treeRelations lists a database's tables and views as leaves (scoped by the
// p.database param the parent node supplies).
func treeRelations(rc *plugin.RequestContext) (any, error) {
	tables, err := listTables(rc)
	if err != nil {
		return nil, err
	}
	views, err := listViews(rc)
	if err != nil {
		return nil, err
	}
	nodes := []plugin.TreeNode{}
	add := func(res any, iconName string) {
		for _, r := range res.(plugin.Page[plugin.TableRow]).Items {
			ref, ok := r[plugin.RowRef].(plugin.ResourceIdentity)
			if !ok || ref.Kind == "" {
				continue
			}
			nodes = append(nodes, plugin.TreeNode{Key: ref.Kind + ":" + ref.UID, Label: fmt.Sprint(r["name"]), Icon: plugin.Lucide(iconName), Ref: &ref, Leaf: true})
		}
	}
	add(tables, "table-2")
	add(views, "panel-top")
	total := len(nodes)
	return plugin.Page[plugin.TreeNode]{Items: nodes, Total: &total}, nil
}

func treeUsers(rc *plugin.RequestContext) (any, error) {
	return treeFromPage(rc, "user", "user", "user", listUsers)
}

func listDatabases(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `
SELECT s.SCHEMA_NAME AS name, s.DEFAULT_CHARACTER_SET_NAME AS charset, s.DEFAULT_COLLATION_NAME AS collation,
       COALESCE(t.tables, 0) AS tables, COALESCE(v.views, 0) AS views
FROM information_schema.SCHEMATA s
LEFT JOIN (
  SELECT TABLE_SCHEMA, COUNT(*) AS tables
  FROM information_schema.TABLES
  WHERE TABLE_TYPE = 'BASE TABLE'
  GROUP BY TABLE_SCHEMA
) t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
LEFT JOIN (
  SELECT TABLE_SCHEMA, COUNT(*) AS views
  FROM information_schema.TABLES
  WHERE TABLE_TYPE = 'VIEW'
  GROUP BY TABLE_SCHEMA
) v ON v.TABLE_SCHEMA = s.SCHEMA_NAME
WHERE s.SCHEMA_NAME NOT IN ('information_schema', 'performance_schema', 'sys')
ORDER BY s.SCHEMA_NAME`, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name := fmt.Sprint(r["name"])
		r[plugin.RowRef] = plugin.ResourceIdentity{Kind: "database", Name: name, UID: name}
	}
	return plugin.PageRows(rc, rows)
}

func databaseOverview(rc *plugin.RequestContext) (any, error) {
	database, err := myIdent.Existing(rc.Param("database"))
	if err != nil {
		return nil, err
	}
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `
SELECT s.SCHEMA_NAME AS name, s.DEFAULT_CHARACTER_SET_NAME AS charset, s.DEFAULT_COLLATION_NAME AS collation,
       VERSION() AS version,
       COALESCE(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0) AS size,
       COUNT(CASE WHEN t.TABLE_TYPE = 'BASE TABLE' THEN 1 END) AS tables,
       COUNT(CASE WHEN t.TABLE_TYPE = 'VIEW' THEN 1 END) AS views
FROM information_schema.SCHEMATA s
LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
WHERE s.SCHEMA_NAME = ?
GROUP BY s.SCHEMA_NAME, s.DEFAULT_CHARACTER_SET_NAME, s.DEFAULT_COLLATION_NAME`, []any{database})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.ErrNotFound
	}
	return rows[0], nil
}

func listTables(rc *plugin.RequestContext) (any, error) {
	return relationList(rc, "BASE TABLE", "table")
}

const relationGraphSQL = `
SELECT CONSTRAINT_NAME AS constraint_name,
       TABLE_SCHEMA AS child_schema, TABLE_NAME AS child_table, COLUMN_NAME AS child_column,
       REFERENCED_TABLE_SCHEMA AS parent_schema, REFERENCED_TABLE_NAME AS parent_table, REFERENCED_COLUMN_NAME AS parent_column
FROM information_schema.KEY_COLUMN_USAGE
WHERE REFERENCED_TABLE_NAME IS NOT NULL
  AND TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'sys', 'mysql')
  AND (? = '' OR TABLE_SCHEMA = ?)
ORDER BY CONSTRAINT_NAME, ORDINAL_POSITION`

// COLUMN_KEY also reads PRI for a UNIQUE NOT NULL column on a table without a
// primary key, so the flag comes from the PRIMARY constraint itself.
const relationColumnsSQL = `
SELECT c.TABLE_SCHEMA AS table_schema, c.TABLE_NAME AS table_name, c.COLUMN_NAME AS column_name,
       c.COLUMN_TYPE AS data_type, k.COLUMN_NAME IS NOT NULL AS is_pk
FROM information_schema.COLUMNS c
LEFT JOIN information_schema.KEY_COLUMN_USAGE k
  ON k.TABLE_SCHEMA = c.TABLE_SCHEMA AND k.TABLE_NAME = c.TABLE_NAME
 AND k.COLUMN_NAME = c.COLUMN_NAME AND k.CONSTRAINT_NAME = 'PRIMARY'
WHERE c.TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'sys', 'mysql')
  AND (? = '' OR c.TABLE_SCHEMA = ?)
ORDER BY c.TABLE_SCHEMA, c.TABLE_NAME, c.ORDINAL_POSITION`

func relationGraph(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	database, err := myIdent.Optional(rc.Query().Get("p.database"))
	if err != nil {
		return nil, err
	}
	colRows, err := queryRows(rc.Ctx, s, relationColumnsSQL, []any{database, database})
	if err != nil {
		return nil, err
	}
	fkRows, err := queryRows(rc.Ctx, s, relationGraphSQL, []any{database, database})
	if err != nil {
		return nil, err
	}
	columns := make([]sqldb.TableColumn, 0, len(colRows))
	for _, r := range colRows {
		columns = append(columns, sqldb.TableColumnFromRow(r))
	}
	fks := make([]sqldb.ForeignKey, 0, len(fkRows))
	for _, r := range fkRows {
		fks = append(fks, sqldb.ForeignKeyFromRow(r))
	}
	return sqldb.RelationGraph(columns, fks), nil
}

func listViews(rc *plugin.RequestContext) (any, error) {
	return relationList(rc, "VIEW", "view")
}

func relationList(rc *plugin.RequestContext, tableType string, refKind string) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	database, err := myIdent.Optional(rc.Query().Get("p.database"))
	if err != nil {
		return nil, err
	}
	sqlText := `
SELECT TABLE_NAME AS name, TABLE_SCHEMA AS ` + "`database`" + `, ENGINE AS engine,
       TABLE_ROWS AS ` + "`rows`" + `, COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0) AS size,
       TABLE_COLLATION AS collation, NULL AS definer, NULL AS updatable
FROM information_schema.TABLES
WHERE TABLE_TYPE = ? AND TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'sys')
  AND (? = '' OR TABLE_SCHEMA = ?)
ORDER BY TABLE_SCHEMA, TABLE_NAME`
	if tableType == "VIEW" {
		sqlText = `
SELECT t.TABLE_NAME AS name, t.TABLE_SCHEMA AS ` + "`database`" + `, t.ENGINE AS engine,
       t.TABLE_ROWS AS ` + "`rows`" + `, COALESCE(t.DATA_LENGTH, 0) + COALESCE(t.INDEX_LENGTH, 0) AS size,
       t.TABLE_COLLATION AS collation, v.DEFINER AS definer,
       CASE WHEN v.IS_UPDATABLE = 'YES' THEN true ELSE false END AS updatable
FROM information_schema.TABLES t
JOIN information_schema.VIEWS v ON v.TABLE_SCHEMA = t.TABLE_SCHEMA AND v.TABLE_NAME = t.TABLE_NAME
WHERE t.TABLE_TYPE = ? AND t.TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'sys')
  AND (? = '' OR t.TABLE_SCHEMA = ?)
ORDER BY t.TABLE_SCHEMA, t.TABLE_NAME`
	}
	rows, err := queryRows(rc.Ctx, s, sqlText, []any{tableType, database, database})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name, database := fmt.Sprint(r["name"]), fmt.Sprint(r["database"])
		r[plugin.RowRef] = plugin.ResourceIdentity{Kind: refKind, Namespace: database, Name: name, UID: database + "." + name}
	}
	return plugin.PageRows(rc, rows)
}

func listRoutines(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	database, err := myIdent.Optional(rc.Query().Get("p.database"))
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `
SELECT ROUTINE_NAME AS name, ROUTINE_SCHEMA AS `+"`database`"+`, ROUTINE_TYPE AS `+"`type`"+`,
       DATA_TYPE AS `+"`returns`"+`, DEFINER AS definer, LAST_ALTERED AS modified
FROM information_schema.ROUTINES
WHERE ROUTINE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'sys')
  AND (? = '' OR ROUTINE_SCHEMA = ?)
ORDER BY ROUTINE_SCHEMA, ROUTINE_NAME`, []any{database, database})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name, database, routineType := fmt.Sprint(r["name"]), fmt.Sprint(r["database"]), strings.ToUpper(fmt.Sprint(r["type"]))
		r[plugin.RowRef] = plugin.ResourceIdentity{Kind: "routine", Namespace: database, Name: name, UID: routineID(database, routineType, name)}
	}
	return plugin.PageRows(rc, rows)
}

func listUsers(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	status, err := s.userStatus(rc.Ctx)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `
SELECT u.User AS `+"`user`"+`, u.Host AS host, u.plugin, `+status.columns+`
FROM `+status.from+`
ORDER BY u.User, u.Host`, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		user, host := fmt.Sprint(r["user"]), fmt.Sprint(r["host"])
		r[plugin.RowRef] = plugin.ResourceIdentity{Kind: "user", Namespace: host, Name: user, UID: user + "@" + host}
	}
	return plugin.PageRows(rc, rows)
}

// userStatusSQL selects an account's lock and password expiry from mysql.user
// aliased u, plus the source it needs.
type userStatusSQL struct {
	columns string
	from    string
}

// userStatusFor picks where the server keeps account status. MySQL 5.7+ has
// the columns in mysql.user. MariaDB 10.4+ made mysql.user a view without
// account_locked and keeps the status as JSON in mysql.global_priv, where a
// password_lifetime of -1 means the server default. Anything else reports
// them unknown.
func userStatusFor(columns map[string]bool) userStatusSQL {
	pick := func(column, expr, fallback string) string {
		if columns["user."+column] {
			return expr
		}
		return fallback
	}
	expired := pick("password_expired", "u.password_expired = 'Y' AS password_expired", "NULL AS password_expired")
	if !columns["user.account_locked"] && columns["global_priv.priv"] {
		return userStatusSQL{
			columns: strings.Join([]string{
				"CASE WHEN g.Priv IS NULL THEN NULL ELSE COALESCE(JSON_VALUE(g.Priv, '$.account_locked'), 0) = 1 END AS locked",
				expired,
				"NULLIF(CAST(JSON_VALUE(g.Priv, '$.password_lifetime') AS SIGNED), -1) AS password_lifetime",
			}, ", "),
			from: "mysql.user u LEFT JOIN mysql.global_priv g ON g.User = u.User AND g.Host = u.Host",
		}
	}
	return userStatusSQL{
		columns: strings.Join([]string{
			pick("account_locked", "u.account_locked = 'Y' AS locked", "NULL AS locked"),
			expired,
			pick("password_lifetime", "u.password_lifetime", "NULL AS password_lifetime"),
		}, ", "),
		from: "mysql.user u",
	}
}

// userStatus detects the server's flavour once per session; it cannot change
// while connected.
func (s *Session) userStatus(ctx context.Context) (userStatusSQL, error) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	if s.status != nil {
		return *s.status, nil
	}
	rows, err := queryRows(ctx, s, `
SELECT LOWER(TABLE_NAME) AS tbl, LOWER(COLUMN_NAME) AS name FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = 'mysql'
  AND ((TABLE_NAME = 'user' AND COLUMN_NAME IN ('account_locked', 'password_expired', 'password_lifetime'))
    OR (TABLE_NAME = 'global_priv' AND COLUMN_NAME = 'Priv'))`, nil)
	if err != nil {
		return userStatusSQL{}, err
	}
	has := map[string]bool{}
	for _, r := range rows {
		has[fmt.Sprint(r["tbl"])+"."+fmt.Sprint(r["name"])] = true
	}
	status := userStatusFor(has)
	s.status = &status
	return status, nil
}

func userOverview(rc *plugin.RequestContext) (any, error) {
	user := strings.TrimSpace(rc.Param("user"))
	host := strings.TrimSpace(rc.Param("host"))
	if user == "" || host == "" {
		return nil, fmt.Errorf("%w: user and host are required", plugin.ErrInvalidInput)
	}
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	status, err := s.userStatus(rc.Ctx)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `
SELECT u.User AS `+"`user`"+`, u.Host AS host, u.plugin, `+status.columns+`
FROM `+status.from+`
WHERE u.User = ? AND u.Host = ?`, []any{user, host})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.ErrNotFound
	}
	return rows[0], nil
}

func tableColumnsRoute(rc *plugin.RequestContext) (any, error) {
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `
SELECT COLUMN_NAME AS name, COLUMN_TYPE AS type, IS_NULLABLE = 'YES' AS nullable,
       COLUMN_DEFAULT AS `+"`default`"+`, EXTRA AS extra, ORDINAL_POSITION AS position
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY ORDINAL_POSITION`, []any{database, table})
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i]["database"] = database
		rows[i]["table"] = table
		dbType := fmt.Sprint(rows[i]["type"])
		readOnly := strings.Contains(strings.ToLower(fmt.Sprint(rows[i]["extra"])), "auto_increment") ||
			strings.Contains(strings.ToLower(fmt.Sprint(rows[i]["extra"])), "generated")
		sqldb.AnnotateTableColumn(rows[i], dbType, readOnly)
		sqldb.MarkRedactedColumn(rows[i], s.opts.RedactPatterns)
	}
	return plugin.PageRows(rc, rows)
}

func tableIndexes(rc *plugin.RequestContext) (any, error) {
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `
SELECT INDEX_NAME AS name, COLUMN_NAME AS `+"`column`"+`,
       NON_UNIQUE = 0 AS `+"`unique`"+`, INDEX_TYPE AS type, SEQ_IN_INDEX AS sequence
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY INDEX_NAME, SEQ_IN_INDEX`, []any{database, table})
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i]["database"] = database
		rows[i]["table"] = table
	}
	return plugin.PageRows(rc, rows)
}

func tableConstraints(rc *plugin.RequestContext) (any, error) {
	database, table, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `
SELECT tc.CONSTRAINT_NAME AS name, tc.CONSTRAINT_TYPE AS type, kcu.COLUMN_NAME AS `+"`column`"+`,
       CONCAT_WS('.', kcu.REFERENCED_TABLE_SCHEMA, kcu.REFERENCED_TABLE_NAME, kcu.REFERENCED_COLUMN_NAME) AS referenced
FROM information_schema.TABLE_CONSTRAINTS tc
LEFT JOIN information_schema.KEY_COLUMN_USAGE kcu
  ON kcu.CONSTRAINT_SCHEMA = tc.CONSTRAINT_SCHEMA
 AND kcu.CONSTRAINT_NAME = tc.CONSTRAINT_NAME
 AND kcu.TABLE_SCHEMA = tc.TABLE_SCHEMA
 AND kcu.TABLE_NAME = tc.TABLE_NAME
WHERE tc.TABLE_SCHEMA = ? AND tc.TABLE_NAME = ?
ORDER BY tc.CONSTRAINT_NAME`, []any{database, table})
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i]["database"] = database
		rows[i]["table"] = table
		rows[i]["type"] = strings.ToUpper(fmt.Sprint(rows[i]["type"]))
	}
	return plugin.PageRows(rc, rows)
}

func treeFromPage(rc *plugin.RequestContext, kind string, iconName string, labelKey string, load func(*plugin.RequestContext) (any, error)) (any, error) {
	res, err := load(rc)
	if err != nil {
		return nil, err
	}
	page, ok := res.(plugin.Page[plugin.TableRow])
	if !ok {
		return nil, fmt.Errorf("%w: tree source returned invalid page", plugin.ErrUnavailable)
	}
	nodes := make([]plugin.TreeNode, 0, len(page.Items))
	for _, r := range page.Items {
		ref, _ := r[plugin.RowRef].(plugin.ResourceIdentity)
		if ref.Kind == "" {
			continue
		}
		label := fmt.Sprint(r[labelKey])
		if database := fmt.Sprint(r["database"]); database != "" && database != "<nil>" && kind != "database" {
			label = database + "." + label
		}
		if kind == "user" {
			label = fmt.Sprintf("%s@%s", r["user"], r["host"])
		}
		nodes = append(nodes, plugin.TreeNode{
			Key:   kind + ":" + ref.UID,
			Label: label,
			Icon:  plugin.Lucide(iconName),
			Ref:   &ref,
			Leaf:  true,
		})
	}
	return plugin.Page[plugin.TreeNode]{Items: nodes, NextCursor: page.NextCursor, Total: page.Total}, nil
}

// splitRoutineID splits an id built by routineID. Both names are escaped, so
// the only ':' left are the two separators, whatever the names contain.
func splitRoutineID(id string) ([3]string, bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 || (parts[1] != "FUNCTION" && parts[1] != "PROCEDURE") {
		return [3]string{}, false
	}
	database, err := url.QueryUnescape(parts[0])
	if err != nil {
		return [3]string{}, false
	}
	routine, err := url.QueryUnescape(parts[2])
	if err != nil {
		return [3]string{}, false
	}
	return [3]string{database, parts[1], routine}, true
}

func routineID(database, routineType, routine string) string {
	return url.QueryEscape(database) + ":" + strings.ToUpper(routineType) + ":" + url.QueryEscape(routine)
}

func parseRoutineID(id string) (string, string, string, error) {
	parts, ok := splitRoutineID(id)
	if !ok {
		return "", "", "", fmt.Errorf("%w: routine id is invalid", plugin.ErrInvalidInput)
	}
	database, err := myIdent.Existing(parts[0])
	if err != nil {
		return "", "", "", err
	}
	routine, err := myIdent.Existing(parts[2])
	if err != nil {
		return "", "", "", err
	}
	return database, parts[1], routine, nil
}
