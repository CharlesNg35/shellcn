package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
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
			if key == "_key" {
				continue
			}
			if value != nil && sqldb.RedactColumn(key, patterns) {
				r[key] = sqldb.RedactedValue
			}
		}
	}
}

func pageRows(rc *plugin.RequestContext, rows []plugin.TableRow) (plugin.Page[plugin.TableRow], error) {
	req, err := rc.Page()
	if err != nil {
		return plugin.Page[plugin.TableRow]{}, err
	}
	rows = filterRows(rows, req.Search())
	sortRows(rows, req.Sort)
	total := len(rows)
	start, err := cursorOffset(req.Cursor)
	if err != nil {
		return plugin.Page[plugin.TableRow]{}, err
	}
	if start > len(rows) {
		start = len(rows)
	}
	end := min(start+req.Limit, len(rows))
	next := ""
	if end < len(rows) {
		next = strconv.Itoa(end)
	}
	return plugin.Page[plugin.TableRow]{Items: rows[start:end], NextCursor: next, Total: &total}, nil
}

func filterRows(rows []plugin.TableRow, q string) []plugin.TableRow {
	return plugin.FilterRows(rows, q)
}

func sortRows(rows []plugin.TableRow, keys []plugin.SortKey) {
	if len(keys) == 0 {
		return
	}
	key := keys[0]
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := fmt.Sprint(rows[i][key.Field]), fmt.Sprint(rows[j][key.Field])
		if key.Desc {
			return a > b
		}
		return a < b
	})
}

func cursorOffset(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: cursor must be an offset", plugin.ErrInvalidInput)
	}
	return n, nil
}
