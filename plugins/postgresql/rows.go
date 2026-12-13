package postgresql

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func queryRows(ctx context.Context, pool *pgxpool.Pool, timeout time.Duration, sqlText string, args []any) ([]plugin.TableRow, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	rows, err := pool.Query(ctx, sqlText, append([]any{textResultFormats}, args...)...)
	if err != nil {
		return nil, pgErr(err)
	}
	defer rows.Close()
	names := fieldNames(rows.FieldDescriptions())
	out := []plugin.TableRow{}
	for rows.Next() {
		values, err := rowValues(rows)
		if err != nil {
			return nil, pgErr(err)
		}
		r := plugin.TableRow{}
		for i, name := range names {
			if i < len(values) {
				r[name] = values[i]
			}
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, pgErr(err)
	}
	return out, nil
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

func fieldNames(fields []pgconn.FieldDescription) []string {
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		out = append(out, f.Name)
	}
	return out
}
