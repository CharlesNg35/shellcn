package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func queryRows(ctx context.Context, s *Session, sqlText string, args []any) ([]plugin.TableRow, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.QueryTimeout)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, mysqlErr(err)
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return nil, mysqlErr(err)
	}
	types := databaseTypes(rows)
	out := []plugin.TableRow{}
	for rows.Next() {
		values, err := scanTypedValues(rows, columns, types)
		if err != nil {
			return nil, mysqlErr(err)
		}
		r := plugin.TableRow{}
		for i, name := range columns {
			if i < len(values) {
				r[name] = values[i]
			}
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, mysqlErr(err)
	}
	return out, nil
}

func databaseTypes(rows *sql.Rows) []string {
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil
	}
	out := make([]string, len(types))
	for i, t := range types {
		out[i] = strings.ToLower(t.DatabaseTypeName())
	}
	return out
}

// scanTypedValues reads a row as JSON-safe display values. Text, decimal and
// temporal columns keep MySQL's exact text; only binary columns are shown as
// hex when they are not printable.
func scanTypedValues(rows *sql.Rows, columns, types []string) ([]any, error) {
	values := make([]any, len(columns))
	ptrs := make([]any, len(columns))
	for i := range values {
		ptrs[i] = &values[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	for i, v := range values {
		typ := ""
		if i < len(types) {
			typ = types[i]
		}
		raw, isBytes := v.([]byte)
		switch {
		case !isBytes:
			values[i] = sqldb.DisplayValue(columns[i], v)
		case typ == "json" && json.Valid(raw):
			values[i] = json.RawMessage(append([]byte(nil), raw...))
		case sqldb.BinaryColumnType(typ) || typ == "":
			values[i] = sqldb.DisplayBytes(columns[i], raw)
		default:
			values[i] = string(raw)
		}
	}
	return values, nil
}

func redactRows(rows []plugin.TableRow, patterns []string) {
	for _, r := range rows {
		for key, value := range r {
			if key == plugin.RowKey {
				continue
			}
			if value != nil && sqldb.RedactColumn(key, patterns) {
				r[key] = sqldb.RedactedValue
			}
		}
	}
}
