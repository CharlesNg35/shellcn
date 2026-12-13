package postgresql

import (
	"fmt"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const roleKind = "role"

func roleRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "postgresql.roles.list", Method: plugin.MethodGet, Path: "/roles", Permission: "postgresql.roles.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.roles.list", Handle: listRoles},
		{ID: "postgresql.role.overview", Method: plugin.MethodGet, Path: "/roles/{role}/overview", Permission: "postgresql.roles.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.role.overview", Handle: roleOverview},
		{ID: "postgresql.role.memberships", Method: plugin.MethodGet, Path: "/roles/{role}/memberships", Permission: "postgresql.roles.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.role.memberships", Handle: roleMemberships},
		{ID: "postgresql.role.databases", Method: plugin.MethodGet, Path: "/roles/{role}/databases", Permission: "postgresql.roles.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.role.databases", Handle: roleDatabases},
	}
}

func roleResource() plugin.ResourceType {
	role := map[string]string{"role": "${resource.name}"}
	return plugin.ResourceType{
		Kind: roleKind, Title: "Roles",
		List:    plugin.DataSource{RouteID: "postgresql.roles.list"},
		Columns: roleColumns(),
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}"},
			Tabs: []plugin.Panel{
				{Key: "overview", Label: "Overview", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "postgresql.role.overview", Params: role}, Config: roleDetailConfig()},
				{Key: "memberships", Label: "Membership", Icon: plugin.Lucide("users"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "postgresql.role.memberships", Params: role}, Config: plugin.TableConfig{Columns: membershipColumns(), EmptyText: "This role is not a member of any role and has no members.", Exportable: true}},
				{Key: "databases", Label: "Database privileges", Icon: plugin.Lucide("database"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "postgresql.role.databases", Params: role}, Config: plugin.TableConfig{Columns: roleDatabaseColumns(), EmptyText: "No databases visible.", Exportable: true}},
			},
		},
	}
}

func roleColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Role", Sortable: true, Filterable: true},
		{Key: "login", Label: "Can log in", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "superuser", Label: "Superuser", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "createdb", Label: "Create DB", Type: plugin.ColumnBool},
		{Key: "createrole", Label: "Create role", Type: plugin.ColumnBool},
		{Key: "replication", Label: "Replication", Type: plugin.ColumnBool},
		{Key: "member_of", Label: "Member of"},
		{Key: "sessions", Label: "Sessions", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "connection_limit", Label: "Connection limit"},
		{Key: "valid_until", Label: "Password expires", Type: plugin.ColumnDateTime},
	}
}

func membershipColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "relation", Label: "Relation", Type: plugin.ColumnBadge, Sortable: true, Filterable: true},
		{Key: "role", Label: "Role", Sortable: true, Filterable: true},
		{Key: "admin_option", Label: "Admin option", Type: plugin.ColumnBool},
		{Key: "grantor", Label: "Granted by"},
	}
}

func roleDatabaseColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "database", Label: "Database", Sortable: true, Filterable: true},
		{Key: "owner", Label: "Owner", Type: plugin.ColumnBool},
		{Key: "connect", Label: "Connect", Type: plugin.ColumnBool},
		{Key: "create", Label: "Create schemas", Type: plugin.ColumnBool},
		{Key: "temporary", Label: "Temporary tables", Type: plugin.ColumnBool},
		{Key: "settings", Label: "Role settings"},
	}
}

func roleDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		RawToggle: true,
		Sections: []plugin.ObjectDetailSection{
			{Title: "Role", Fields: []plugin.ObjectDetailField{
				{Key: "name", Label: "Name", Copy: true},
				{Key: "oid", Label: "OID"},
				{Key: "login", Label: "Can log in", Type: plugin.ColumnBool},
				{Key: "connection_limit", Label: "Connection limit"},
				{Key: "valid_until", Label: "Password expires", Type: plugin.ColumnDateTime},
				{Key: "sessions", Label: "Open sessions", Type: plugin.ColumnNumber},
			}},
			{Title: "Attributes", Fields: []plugin.ObjectDetailField{
				{Key: "superuser", Label: "Superuser", Type: plugin.ColumnBool},
				{Key: "createdb", Label: "Create databases", Type: plugin.ColumnBool},
				{Key: "createrole", Label: "Create roles", Type: plugin.ColumnBool},
				{Key: "inherit", Label: "Inherit privileges", Type: plugin.ColumnBool},
				{Key: "replication", Label: "Replication", Type: plugin.ColumnBool},
				{Key: "bypassrls", Label: "Bypass row security", Type: plugin.ColumnBool},
			}},
			{Title: "Membership", Fields: []plugin.ObjectDetailField{
				{Key: "member_of", Label: "Member of"},
				{Key: "members", Label: "Members"},
				{Key: "settings", Label: "Settings"},
			}},
		},
	}
}

const roleSelect = `
SELECT r.oid::bigint AS oid, r.rolname AS name, r.rolcanlogin AS login, r.rolsuper AS superuser,
       r.rolcreatedb AS createdb, r.rolcreaterole AS createrole, r.rolinherit AS inherit,
       r.rolreplication AS replication, r.rolbypassrls AS bypassrls,
       CASE WHEN r.rolconnlimit < 0 THEN 'unlimited' ELSE r.rolconnlimit::text END AS connection_limit,
       r.rolvaliduntil AS valid_until,
       (SELECT string_agg(g.rolname, ', ' ORDER BY g.rolname) FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid WHERE m.member = r.oid) AS member_of,
       (SELECT string_agg(u.rolname, ', ' ORDER BY u.rolname) FROM pg_auth_members m JOIN pg_roles u ON u.oid = m.member WHERE m.roleid = r.oid) AS members,
       (SELECT string_agg(array_to_string(s.setconfig, ', '), '; ') FROM pg_db_role_setting s WHERE s.setrole = r.oid AND s.setdatabase = 0) AS settings,
       (SELECT count(*) FROM pg_stat_activity a WHERE a.usesysid = r.oid) AS sessions
FROM pg_roles r`

func listRoles(rc *plugin.RequestContext) (any, error) {
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	pool, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, roleSelect+`
WHERE r.rolname !~ '^pg_'
ORDER BY r.rolname`, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name := fmt.Sprint(r["name"])
		r[plugin.RowRef] = plugin.ResourceIdentity{Kind: roleKind, Name: name, UID: name}
	}
	return plugin.PageRows(rc, rows)
}

func roleOverview(rc *plugin.RequestContext) (any, error) {
	role, err := roleParam(rc)
	if err != nil {
		return nil, err
	}
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	pool, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, roleSelect+`
WHERE r.rolname = $1`, []any{role})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.ErrNotFound
	}
	return rows[0], nil
}

func roleMemberships(rc *plugin.RequestContext) (any, error) {
	role, err := roleParam(rc)
	if err != nil {
		return nil, err
	}
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	pool, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT 'member of' AS relation, g.rolname AS role, m.admin_option, gr.rolname AS grantor
FROM pg_auth_members m
JOIN pg_roles r ON r.oid = m.member
JOIN pg_roles g ON g.oid = m.roleid
LEFT JOIN pg_roles gr ON gr.oid = m.grantor
WHERE r.rolname = $1
UNION ALL
SELECT 'has member', u.rolname, m.admin_option, gr.rolname
FROM pg_auth_members m
JOIN pg_roles r ON r.oid = m.roleid
JOIN pg_roles u ON u.oid = m.member
LEFT JOIN pg_roles gr ON gr.oid = m.grantor
WHERE r.rolname = $1
ORDER BY 1 DESC, 2`, []any{role})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name := fmt.Sprint(r["role"])
		r["_id"] = fmt.Sprint(r["relation"]) + ":" + name
		r[plugin.RowRef] = plugin.ResourceIdentity{Kind: roleKind, Name: name, UID: name}
	}
	return plugin.PageRows(rc, rows)
}

func roleDatabases(rc *plugin.RequestContext) (any, error) {
	role, err := roleParam(rc)
	if err != nil {
		return nil, err
	}
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	pool, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT d.datname AS database, d.datdba = r.oid AS owner,
       has_database_privilege(r.oid, d.oid, 'CONNECT') AS connect,
       has_database_privilege(r.oid, d.oid, 'CREATE') AS "create",
       has_database_privilege(r.oid, d.oid, 'TEMPORARY') AS temporary,
       (SELECT array_to_string(s.setconfig, ', ') FROM pg_db_role_setting s WHERE s.setrole = r.oid AND s.setdatabase = d.oid) AS settings
FROM pg_database d
CROSS JOIN pg_roles r
WHERE r.rolname = $1 AND NOT d.datistemplate
ORDER BY d.datname`, []any{role})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		name := fmt.Sprint(r["database"])
		r["_id"] = name
		r[plugin.RowRef] = plugin.ResourceIdentity{Kind: "database", Name: name, UID: name}
	}
	return plugin.PageRows(rc, rows)
}

func roleParam(rc *plugin.RequestContext) (string, error) {
	role := strings.TrimSpace(rc.ParamOrQuery("role"))
	if role == "" {
		return "", fmt.Errorf("%w: role is required", plugin.ErrInvalidInput)
	}
	return role, nil
}
