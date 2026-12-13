package postgresql

import (
	"context"

	"github.com/jackc/pgx/v5/pgconn"
)

// sourceColumns names the table columns each result column of statement
// reads: the one it selects, or every column of a table whose whole row it
// is (select c from customers c, array_agg(c)); none for an expression. It
// describes the statement before it runs, because the connection is busy
// while rows are read and progress frames are masked as they go. Any failure
// leaves the sources unknown; the statement then reports its own error.
//
// PostgreSQL reports no source through a set operation (UNION), a function
// of a row (row_to_json(c)) or any other expression, and names a view's own
// column for a view, so those are masked by name only.
func (c *queryConn) sourceColumns(ctx context.Context, statement string) [][]string {
	desc, err := c.conn.PgConn().Prepare(ctx, "", statement, nil)
	if err != nil || len(desc.Fields) == 0 {
		return nil
	}
	if err := c.loadAttnames(ctx, desc.Fields); err != nil {
		return nil
	}
	if err := c.loadRowColumns(ctx, desc.Fields); err != nil {
		return nil
	}
	out := make([][]string, len(desc.Fields))
	for i, f := range desc.Fields {
		if name := c.attnames[f.TableOID][f.TableAttributeNumber]; name != "" {
			out[i] = []string{name}
		} else {
			out[i] = c.rowColumns[f.DataTypeOID]
		}
	}
	return out
}

func (c *queryConn) loadRowColumns(ctx context.Context, fields []pgconn.FieldDescription) error {
	if c.rowColumns == nil {
		c.rowColumns = map[uint32][]string{}
	}
	var missing []uint32
	for _, f := range fields {
		if f.TableOID != 0 && f.TableAttributeNumber != 0 {
			continue
		}
		if _, ok := c.rowColumns[f.DataTypeOID]; !ok {
			c.rowColumns[f.DataTypeOID] = nil
			missing = append(missing, f.DataTypeOID)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	rows, err := c.conn.Query(ctx, `select t.oid, a.attname
from pg_catalog.pg_type t
left join pg_catalog.pg_type e on e.oid = t.typelem
join pg_catalog.pg_attribute a on a.attrelid = coalesce(nullif(t.typrelid, 0), e.typrelid) and a.attnum > 0 and not a.attisdropped
where t.oid = any($1)`, missing)
	if err != nil {
		for _, oid := range missing {
			delete(c.rowColumns, oid)
		}
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			oid  uint32
			name string
		)
		if err := rows.Scan(&oid, &name); err != nil {
			return err
		}
		c.rowColumns[oid] = append(c.rowColumns[oid], name)
	}
	return rows.Err()
}

func (c *queryConn) loadAttnames(ctx context.Context, fields []pgconn.FieldDescription) error {
	if c.attnames == nil {
		c.attnames = map[uint32]map[uint16]string{}
	}
	var missing []uint32
	for _, f := range fields {
		if f.TableOID == 0 || f.TableAttributeNumber == 0 {
			continue
		}
		if _, ok := c.attnames[f.TableOID]; !ok {
			c.attnames[f.TableOID] = nil
			missing = append(missing, f.TableOID)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	rows, err := c.conn.Query(ctx, `select attrelid::oid, attnum, attname from pg_catalog.pg_attribute where attrelid = any($1) and attnum > 0`, missing)
	if err != nil {
		for _, oid := range missing {
			delete(c.attnames, oid)
		}
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			oid    uint32
			attnum int16
			name   string
		)
		if err := rows.Scan(&oid, &attnum, &name); err != nil {
			return err
		}
		if c.attnames[oid] == nil {
			c.attnames[oid] = map[uint16]string{}
		}
		c.attnames[oid][uint16(attnum)] = name
	}
	return rows.Err()
}
