package mysql

import (
	"context"
	"database/sql"
	"strings"
)

// literalQuoter renders values as single-quoted string literals for one
// session's sql_mode. A literal quoted for NO_BACKSLASH_ESCAPES and parsed with
// backslash escapes on can end early, so only execWithLiterals creates one: it
// reads the mode on the connection that then runs the statement.
type literalQuoter struct{ noBackslashEscapes bool }

func (q literalQuoter) quote(s string) string {
	if !q.noBackslashEscapes {
		s = strings.ReplaceAll(s, `\`, `\\`)
	}
	return "'" + strings.ReplaceAll(s, `'`, `''`) + "'"
}

// execWithLiterals builds and runs a statement with quoted literals on one
// pinned connection, quoting for that connection's sql_mode.
func execWithLiterals(ctx context.Context, db *sql.DB, build func(quote func(string) string) (string, error)) error {
	return withLiterals(ctx, db, func(conn *sql.Conn, quote func(string) string) error {
		stmt, err := build(quote)
		if err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return mysqlErr(err)
		}
		return nil
	})
}

// withLiterals pins one connection, reads its sql_mode and hands fn a quoter
// valid only for statements run on that same connection.
func withLiterals(ctx context.Context, db *sql.DB, fn func(conn *sql.Conn, quote func(string) string) error) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return mysqlErr(err)
	}
	defer func() { _ = conn.Close() }()
	var mode string
	if err := conn.QueryRowContext(ctx, "SELECT @@SESSION.sql_mode").Scan(&mode); err != nil {
		return mysqlErr(err)
	}
	q := literalQuoter{noBackslashEscapes: strings.Contains(strings.ToUpper(mode), "NO_BACKSLASH_ESCAPES")}
	return fn(conn, q.quote)
}
