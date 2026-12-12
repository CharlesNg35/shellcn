package mysql

import (
	"fmt"
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// grantPrivilegeAllowlist is the closed set of privileges the grant action
// accepts. Privileges are not quotable literals, so they are matched against
// this allowlist and emitted verbatim — never interpolated from raw input.
var grantPrivilegeAllowlist = []string{
	"ALL PRIVILEGES",
	"ALTER",
	"ALTER ROUTINE",
	"CREATE",
	"CREATE ROUTINE",
	"CREATE TEMPORARY TABLES",
	"CREATE USER",
	"CREATE VIEW",
	"DELETE",
	"DROP",
	"EVENT",
	"EXECUTE",
	"GRANT OPTION",
	"INDEX",
	"INSERT",
	"LOCK TABLES",
	"PROCESS",
	"REFERENCES",
	"RELOAD",
	"SELECT",
	"SHOW DATABASES",
	"SHOW VIEW",
	"TRIGGER",
	"UPDATE",
}

// normalizeStringList accepts a privilege list supplied as a multiselect array
// or a comma-separated string, returning trimmed, non-empty entries.
func normalizeStringList(v any) []string {
	var raw []string
	switch t := v.(type) {
	case string:
		raw = strings.Split(t, ",")
	case []string:
		raw = t
	case []any:
		for _, item := range t {
			raw = append(raw, fmt.Sprint(item))
		}
	}
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// quoteLiteral renders a value as a MySQL single-quoted string literal, escaping
// the backslash and single-quote that could otherwise break out of the quotes.
// Used for account names, hosts, and passwords, which are literals (not idents).
func quoteLiteral(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return "'" + s + "'"
}

// userSpec parses and validates a user/host pair into quoted literals plus the
// 'user'@'host' account reference MySQL expects.
func userSpec(user, host string) (account string, err error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return "", fmt.Errorf("%w: a username is required", plugin.ErrInvalidInput)
	}
	host = strings.TrimSpace(host)
	if host == "" {
		host = "%"
	}
	return quoteLiteral(user) + "@" + quoteLiteral(host), nil
}

// grantClause validates a privilege list against the allowlist and a scope of
// the form *.*, db.*, or db.table, returning the "<privileges> ON <scope>"
// fragment. Scope identifiers are quoted; '*' is preserved as the wildcard.
func grantClause(privileges any, scope string) (string, error) {
	privs := normalizeStringList(privileges)
	if len(privs) == 0 {
		return "", fmt.Errorf("%w: at least one privilege is required", plugin.ErrInvalidInput)
	}
	allowed := map[string]bool{}
	for _, p := range grantPrivilegeAllowlist {
		allowed[p] = true
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(privs))
	for _, p := range privs {
		p = strings.ToUpper(strings.TrimSpace(p))
		if !allowed[p] {
			return "", fmt.Errorf("%w: unsupported privilege %q", plugin.ErrInvalidInput, p)
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	target, err := grantScope(scope)
	if err != nil {
		return "", err
	}
	return strings.Join(out, ", ") + " ON " + target, nil
}

func grantScope(scope string) (string, error) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		scope = "*.*"
	}
	database, object, found := strings.Cut(scope, ".")
	if !found {
		return "", fmt.Errorf("%w: scope must be database.object (e.g. *.* or app.users)", plugin.ErrInvalidInput)
	}
	dbPart := "*"
	if database != "*" {
		safe, err := sqldb.SafeIdentifier(database)
		if err != nil {
			return "", err
		}
		dbPart = quoteIdent(safe)
	}
	objPart := "*"
	if object != "*" {
		safe, err := sqldb.SafeIdentifier(object)
		if err != nil {
			return "", err
		}
		objPart = quoteIdent(safe)
	}
	return dbPart + "." + objPart, nil
}

func createUser(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var req struct {
		Username string `json:"username" validate:"required"`
		Host     string `json:"host"`
		Password string `json:"password"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	account, err := userSpec(req.Username, req.Host)
	if err != nil {
		return nil, err
	}
	stmt := "CREATE USER " + account
	if pw := req.Password; pw != "" {
		stmt += " IDENTIFIED BY " + quoteLiteral(pw)
	}
	if _, err := s.db.ExecContext(rc.Ctx, stmt); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func grantUser(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	account, err := userSpec(rc.Param("user"), rc.Param("host"))
	if err != nil {
		return nil, err
	}
	var req struct {
		Privileges any    `json:"privileges" validate:"required"`
		Scope      string `json:"scope"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	clause, err := grantClause(req.Privileges, req.Scope)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, "GRANT "+clause+" TO "+account); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func dropUser(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	account, err := userSpec(rc.Param("user"), rc.Param("host"))
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(rc.Ctx, "DROP USER "+account); err != nil {
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}
