package postgresql

import (
	"context"

	"github.com/jackc/pgx/v5/pgconn"
)

// sourceColumns names the table column each result column of statement
// reads, "" where it reads none (an expression). It describes the statement
// before it runs, because the connection is busy while rows are read and
// progress frames are masked as they go. Any failure leaves the sources
// unknown; the statement then reports its own error.
func (c *queryConn) sourceColumns(ctx context.Context, statement string) []string {
	desc, err := c.conn.PgConn().Prepare(ctx, "", statement, nil)
	if err != nil || len(desc.Fields) == 0 {
		return nil
	}
	if err := c.loadAttnames(ctx, desc.Fields); err != nil {
		return nil
	}
	out := make([]string, len(desc.Fields))
	for i, f := range desc.Fields {
		out[i] = c.attnames[f.TableOID][f.TableAttributeNumber]
	}
	return out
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
