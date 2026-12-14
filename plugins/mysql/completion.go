package mysql

import (
	"fmt"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const completionRelationsSQL = `
SELECT TABLE_SCHEMA AS database_name, TABLE_NAME AS name, TABLE_TYPE AS kind, TABLE_COMMENT AS comment
FROM information_schema.TABLES
WHERE TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'sys', 'mysql') AND (? = '' OR TABLE_SCHEMA = ?)
ORDER BY TABLE_SCHEMA, TABLE_NAME`

const completionColumnsSelect = `
SELECT TABLE_SCHEMA AS database_name, TABLE_NAME AS relation, COLUMN_NAME AS name, COLUMN_TYPE AS type, IS_NULLABLE AS nullable, COLUMN_KEY AS column_key
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'sys', 'mysql')`

// completionColumnsSQL puts the default database's tables first, so a catalog
// cut at the column cap keeps the ones most likely typed.
const completionColumnsSQL = completionColumnsSelect + ` AND (? = '' OR TABLE_SCHEMA = ?)
ORDER BY (TABLE_SCHEMA = ?) DESC, TABLE_SCHEMA, TABLE_NAME, ORDINAL_POSITION
LIMIT ?`

const tableColumnsCompletionSQL = completionColumnsSelect + ` AND TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY ORDINAL_POSITION
LIMIT ?`

const completionRoutinesSQL = `
SELECT r.ROUTINE_NAME AS name, r.DTD_IDENTIFIER AS returns, r.ROUTINE_COMMENT AS comment,
       GROUP_CONCAT(CONCAT(p.PARAMETER_NAME, ' ', p.DTD_IDENTIFIER) ORDER BY p.ORDINAL_POSITION SEPARATOR ', ') AS params
FROM information_schema.ROUTINES r
LEFT JOIN information_schema.PARAMETERS p
  ON p.SPECIFIC_SCHEMA = r.ROUTINE_SCHEMA AND p.SPECIFIC_NAME = r.SPECIFIC_NAME AND p.ORDINAL_POSITION > 0
WHERE r.ROUTINE_TYPE = 'FUNCTION' AND r.ROUTINE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'sys', 'mysql') AND (? = '' OR r.ROUTINE_SCHEMA = ?)
GROUP BY r.ROUTINE_SCHEMA, r.SPECIFIC_NAME, r.ROUTINE_NAME, r.DTD_IDENTIFIER, r.ROUTINE_COMMENT`

var completionKeywords = []string{"ORDER BY", "GROUP BY", "LEFT JOIN", "INNER JOIN", "ON DUPLICATE KEY UPDATE", "CREATE TABLE", "ALTER TABLE", "INSERT INTO", "DELETE FROM"}

// completionRoute serves the console's catalog: tables and views of the
// picked database (every database when none is picked), their typed columns,
// stored functions and the common built-ins with signatures. With the
// relation param it serves that one table's columns.
func completionRoute(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if relation := rc.ParamOrQuery(plugin.CompletionRelationParam); relation != "" {
		return tableColumnsCompletion(rc, s, relation)
	}
	database, err := myIdent.Optional(rc.Query().Get("p.database"))
	if err != nil {
		return nil, err
	}
	def := database
	if def == "" {
		def = s.opts.Database
	}
	cat := sqldb.NewCatalog(def)
	cat.Keywords(completionKeywords...)
	relations, err := queryRows(rc.Ctx, s, completionRelationsSQL, []any{database, database})
	if err != nil {
		return nil, err
	}
	for _, r := range relations {
		db := fmt.Sprint(r["database_name"])
		cat.Namespace(db, "database")
		cat.Table(db, fmt.Sprint(r["name"]), fmt.Sprint(r["kind"]) == "VIEW", text(r["comment"]))
	}
	columns, err := queryRows(rc.Ctx, s, completionColumnsSQL, []any{database, database, def, sqldb.CatalogColumnCap + 1})
	if err != nil {
		return nil, err
	}
	addColumns(cat, columns)
	routines, err := queryRows(rc.Ctx, s, completionRoutinesSQL, []any{database, database})
	if err != nil {
		return nil, err
	}
	for _, r := range routines {
		cat.Function(fmt.Sprint(r["name"]), sqldb.SplitParams(text(r["params"])), text(r["returns"]), text(r["comment"]))
	}
	for _, f := range builtinFunctions {
		cat.Function(f.name, f.params, f.returns, f.info)
	}
	return cat.Result(), nil
}

func tableColumnsCompletion(rc *plugin.RequestContext, s *Session, relation string) (any, error) {
	database, table, ok := sqldb.SplitRelation(relation)
	if !ok {
		return nil, fmt.Errorf("%w: relation must be database.table", plugin.ErrInvalidInput)
	}
	rows, err := queryRows(rc.Ctx, s, tableColumnsCompletionSQL, []any{database, table, sqldb.CatalogColumnCap})
	if err != nil {
		return nil, err
	}
	cat := sqldb.NewCatalog(database)
	addColumns(cat, rows)
	return cat.Result(), nil
}

func addColumns(cat *sqldb.Catalog, rows []plugin.TableRow) {
	for _, r := range rows {
		var notes []string
		if fmt.Sprint(r["column_key"]) == "PRI" {
			notes = append(notes, "primary key")
		} else if fmt.Sprint(r["nullable"]) == "NO" {
			notes = append(notes, "not null")
		}
		cat.Column(fmt.Sprint(r["database_name"]), fmt.Sprint(r["relation"]), fmt.Sprint(r["name"]), fmt.Sprint(r["type"]), notes...)
	}
}

func text(v any) string {
	if v == nil {
		return ""
	}
	switch b := v.(type) {
	case []byte:
		return string(b)
	}
	return fmt.Sprint(v)
}

type builtin struct {
	name    string
	params  []string
	returns string
	info    string
}

func fn(name, returns, info string, params ...string) builtin {
	return builtin{name: name, params: append([]string{}, params...), returns: returns, info: info}
}

// builtinFunctions are the MySQL built-ins people reach for most; the server
// has no catalog of them.
var builtinFunctions = []builtin{
	fn("COUNT", "BIGINT", "Number of rows, or of non-NULL values of expr", "expr"),
	fn("SUM", "DECIMAL", "Sum of the values", "expr"),
	fn("AVG", "DECIMAL", "Average of the values", "expr"),
	fn("MIN", "", "Smallest value", "expr"),
	fn("MAX", "", "Largest value", "expr"),
	fn("GROUP_CONCAT", "TEXT", "Values of a group joined into one string", "expr", "ORDER BY ...", "SEPARATOR str"),
	fn("JSON_ARRAYAGG", "JSON", "Values of a group as a JSON array", "expr"),
	fn("JSON_OBJECTAGG", "JSON", "Key/value pairs of a group as a JSON object", "key", "value"),
	fn("CONCAT", "VARCHAR", "Strings joined together", "str1", "str2", "..."),
	fn("CONCAT_WS", "VARCHAR", "Strings joined with a separator", "separator", "str1", "str2", "..."),
	fn("SUBSTRING", "VARCHAR", "Part of a string", "str", "pos", "len"),
	fn("SUBSTRING_INDEX", "VARCHAR", "String before the nth delimiter", "str", "delim", "count"),
	fn("REPLACE", "VARCHAR", "Every occurrence of from_str replaced", "str", "from_str", "to_str"),
	fn("LENGTH", "INT", "Length in bytes", "str"),
	fn("CHAR_LENGTH", "INT", "Length in characters", "str"),
	fn("LOWER", "VARCHAR", "Lower-case string", "str"),
	fn("UPPER", "VARCHAR", "Upper-case string", "str"),
	fn("TRIM", "VARCHAR", "String without leading and trailing spaces", "str"),
	fn("LPAD", "VARCHAR", "String left-padded to len", "str", "len", "padstr"),
	fn("RPAD", "VARCHAR", "String right-padded to len", "str", "len", "padstr"),
	fn("LEFT", "VARCHAR", "Leftmost len characters", "str", "len"),
	fn("RIGHT", "VARCHAR", "Rightmost len characters", "str", "len"),
	fn("LOCATE", "INT", "Position of substr in str", "substr", "str", "pos"),
	fn("REGEXP_LIKE", "INT", "Whether expr matches the pattern", "expr", "pattern", "match_type"),
	fn("REGEXP_REPLACE", "VARCHAR", "Matches of the pattern replaced", "expr", "pattern", "repl"),
	fn("FORMAT", "VARCHAR", "Number formatted as #,###.##", "X", "D", "locale"),
	fn("COALESCE", "", "First non-NULL argument", "value1", "value2", "..."),
	fn("IFNULL", "", "expr2 when expr1 is NULL", "expr1", "expr2"),
	fn("NULLIF", "", "NULL when expr1 = expr2", "expr1", "expr2"),
	fn("IF", "", "expr2 when expr1 is true, else expr3", "expr1", "expr2", "expr3"),
	fn("GREATEST", "", "Largest argument", "value1", "value2", "..."),
	fn("LEAST", "", "Smallest argument", "value1", "value2", "..."),
	fn("CAST", "", "Value converted to a type", "expr AS type"),
	fn("CONVERT", "", "Value converted to a type or character set", "expr", "type"),
	fn("ROUND", "DECIMAL", "Number rounded to D decimals", "X", "D"),
	fn("FLOOR", "BIGINT", "Largest integer not greater than X", "X"),
	fn("CEIL", "BIGINT", "Smallest integer not less than X", "X"),
	fn("ABS", "", "Absolute value", "X"),
	fn("MOD", "", "Remainder of N divided by M", "N", "M"),
	fn("RAND", "DOUBLE", "Random number in [0, 1)", "seed"),
	fn("NOW", "DATETIME", "Current date and time", "fsp"),
	fn("CURDATE", "DATE", "Current date"),
	fn("CURRENT_TIMESTAMP", "DATETIME", "Current date and time", "fsp"),
	fn("UTC_TIMESTAMP", "DATETIME", "Current UTC date and time", "fsp"),
	fn("DATE", "DATE", "Date part of a datetime", "expr"),
	fn("DATE_FORMAT", "VARCHAR", "Date formatted with a pattern", "date", "format"),
	fn("DATE_ADD", "DATETIME", "Date plus an interval", "date", "INTERVAL expr unit"),
	fn("DATE_SUB", "DATETIME", "Date minus an interval", "date", "INTERVAL expr unit"),
	fn("DATEDIFF", "INT", "Days between two dates", "expr1", "expr2"),
	fn("TIMESTAMPDIFF", "BIGINT", "Difference in the given unit", "unit", "datetime_expr1", "datetime_expr2"),
	fn("STR_TO_DATE", "DATETIME", "String parsed with a format", "str", "format"),
	fn("UNIX_TIMESTAMP", "BIGINT", "Seconds since the epoch", "date"),
	fn("FROM_UNIXTIME", "DATETIME", "Datetime of a Unix timestamp", "unix_timestamp", "format"),
	fn("YEAR", "INT", "Year of a date", "date"),
	fn("MONTH", "INT", "Month of a date", "date"),
	fn("DAY", "INT", "Day of the month", "date"),
	fn("JSON_EXTRACT", "JSON", "Value at a path in a JSON document", "json_doc", "path", "..."),
	fn("JSON_UNQUOTE", "VARCHAR", "JSON string without quotes", "json_val"),
	fn("JSON_OBJECT", "JSON", "JSON object of key/value pairs", "key", "val", "..."),
	fn("JSON_ARRAY", "JSON", "JSON array of the values", "val", "..."),
	fn("JSON_CONTAINS", "INT", "Whether target contains candidate", "target", "candidate", "path"),
	fn("JSON_SET", "JSON", "Document with values set at paths", "json_doc", "path", "val", "..."),
	fn("ROW_NUMBER", "BIGINT", "Number of the row within its partition"),
	fn("RANK", "BIGINT", "Rank of the row within its partition, with gaps"),
	fn("DENSE_RANK", "BIGINT", "Rank of the row within its partition, without gaps"),
	fn("LAG", "", "Value from a preceding row", "expr", "N", "default"),
	fn("LEAD", "", "Value from a following row", "expr", "N", "default"),
	fn("UUID", "VARCHAR", "A new UUID"),
	fn("LAST_INSERT_ID", "BIGINT", "Last AUTO_INCREMENT value inserted", "expr"),
	fn("DATABASE", "VARCHAR", "Current database"),
	fn("VERSION", "VARCHAR", "Server version"),
	fn("SLEEP", "INT", "Sleeps for the given seconds", "duration"),
}
