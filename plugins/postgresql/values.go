package postgresql

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// textOIDs are fetched in PostgreSQL's own text format: their Go decodings
// (pgtype structs, float-rounded decimals, UTC-shifted dates) are lossy or
// unreadable, while the server's text is exact and what psql shows.
var textOIDs = []uint32{
	pgtype.NumericOID, pgtype.NumericArrayOID,
	pgtype.Int8ArrayOID,
	pgtype.IntervalOID, pgtype.IntervalArrayOID,
	pgtype.TimeOID, pgtype.TimeArrayOID,
	pgtype.DateOID, pgtype.DateArrayOID,
	pgtype.TimestampOID, pgtype.TimestampArrayOID,
	pgtype.TimestamptzOID, pgtype.TimestamptzArrayOID,
	pgtype.UUIDOID, pgtype.UUIDArrayOID,
	pgtype.InetOID, pgtype.InetArrayOID, pgtype.CIDROID, pgtype.CIDRArrayOID,
	pgtype.MacaddrOID, pgtype.PointOID, pgtype.LineOID, pgtype.LsegOID,
	pgtype.BoxOID, pgtype.PathOID, pgtype.PolygonOID, pgtype.CircleOID,
	pgtype.BitOID, pgtype.VarbitOID, pgtype.TIDOID, pgtype.XIDOID, pgtype.CIDOID,
	pgtype.Int4rangeOID, pgtype.Int8rangeOID, pgtype.NumrangeOID,
	pgtype.DaterangeOID, pgtype.TsrangeOID, pgtype.TstzrangeOID,
	pgtype.JSONOID, pgtype.JSONBOID,
}

var (
	textResultFormats = func() pgx.QueryResultFormatsByOID {
		out := pgx.QueryResultFormatsByOID{}
		for _, oid := range textOIDs {
			out[oid] = pgtype.TextFormatCode
		}
		return out
	}()
	textOIDSet = func() map[uint32]bool {
		out := map[uint32]bool{}
		for _, oid := range textOIDs {
			out[oid] = true
		}
		return out
	}()
)

// rowValues converts the current row into JSON-safe display values. JSON
// documents are never decoded, only kept as text: decoding would round big
// numbers and fail on ones a float64 cannot hold.
func rowValues(rows pgx.Rows) ([]any, error) {
	fields := rows.FieldDescriptions()
	raw := rows.RawValues()
	values := make([]any, len(fields))
	dest := make([]any, len(fields))
	for i, f := range fields {
		if isJSONText(f) {
			dest[i] = new([]byte)
		} else {
			dest[i] = &values[i]
		}
	}
	if err := rows.Scan(dest...); err != nil {
		return nil, err
	}
	out := make([]any, len(fields))
	for i, f := range fields {
		switch {
		case i >= len(raw) || raw[i] == nil:
			out[i] = nil
		case isJSONText(f):
			out[i] = plugin.JSONText(raw[i])
		case f.Format == pgtype.TextFormatCode && textOIDSet[f.DataTypeOID]:
			out[i] = string(raw[i])
		default:
			out[i] = sqldb.DisplayValue(f.Name, values[i])
		}
	}
	return out, nil
}

func isJSONText(f pgconn.FieldDescription) bool {
	return f.Format == pgtype.TextFormatCode && (f.DataTypeOID == pgtype.JSONOID || f.DataTypeOID == pgtype.JSONBOID)
}

func columnTypes(m *pgtype.Map, rows pgx.Rows) []string {
	fields := rows.FieldDescriptions()
	out := make([]string, len(fields))
	for i, f := range fields {
		if t, ok := m.TypeForOID(f.DataTypeOID); ok {
			out[i] = t.Name
		}
	}
	return out
}
