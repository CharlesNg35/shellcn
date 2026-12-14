package postgresql

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const preparedSelect = `
SELECT p.gid, p.database, p.owner, p.transaction::text AS xid, p.prepared,
       (p.owner = current_user OR (SELECT r.rolsuper FROM pg_roles r WHERE r.rolname = current_user)) AS allowed
FROM pg_prepared_xacts p`

// maxGIDBytes is PostgreSQL's own limit on a prepared transaction's gid.
const maxGIDBytes = 200

func preparedRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "postgresql.activity.prepared", Method: plugin.MethodGet, Path: "/activity/prepared", Permission: "postgresql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.activity.prepared", Handle: listPrepared},
		{ID: "postgresql.prepared.commit", Method: plugin.MethodPost, Path: "/activity/prepared/commit", Permission: "postgresql.activity.resolve", Risk: plugin.RiskDestructive, Critical: true, ConfirmTarget: plugin.ConfirmParam("gid"), AuditEvent: "postgresql.prepared.commit", Handle: commitPrepared},
		{ID: "postgresql.prepared.rollback", Method: plugin.MethodPost, Path: "/activity/prepared/rollback", Permission: "postgresql.activity.resolve", Risk: plugin.RiskDestructive, Critical: true, ConfirmTarget: plugin.ConfirmParam("gid"), AuditEvent: "postgresql.prepared.rollback", Handle: rollbackPrepared},
	}
}

func preparedActionIDs() []string {
	return []string{"postgresql.prepared.commit", "postgresql.prepared.rollback"}
}

func preparedActions() []plugin.Action {
	canResolve := &plugin.Condition{AllOf: []plugin.Rule{{Field: "canResolve", Op: plugin.OpEq, Value: true}}}
	params := map[string]string{"gid": "${record.gid}"}
	target := "${record.gid}"
	return []plugin.Action{
		{ID: "postgresql.prepared.commit", Label: "Commit", Icon: plugin.Lucide("check-check"), RouteID: "postgresql.prepared.commit", Params: params, Target: target, Confirm: true, ConfirmPhrase: "${record.gid}", ConfirmText: "Its changes become permanent and the locks it holds are released.", VisibleWhen: canResolve, SuccessText: "Prepared transaction committed"},
		{ID: "postgresql.prepared.rollback", Label: "Roll back", Icon: plugin.Lucide("undo-2"), RouteID: "postgresql.prepared.rollback", Params: params, Target: target, Confirm: true, ConfirmPhrase: "${record.gid}", ConfirmText: "Its changes are discarded and the locks it holds are released.", VisibleWhen: canResolve, SuccessText: "Prepared transaction rolled back"},
	}
}

func preparedColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "gid", Label: "Transaction ID", Sortable: true, Filterable: true, Width: "16rem"},
		{Key: "database", Label: "Database", Sortable: true, Filterable: true, Width: "10rem"},
		{Key: "owner", Label: "Owner", Sortable: true, Filterable: true, Width: "9rem"},
		{Key: "prepared", Label: "Prepared", Type: plugin.ColumnRelativeTime, Sortable: true, Width: "10rem"},
		{Key: "xid", Label: "XID", Sortable: true, Width: "8rem"},
	}
}

// preparedTab lists transactions left prepared by two-phase commit. They
// hold their locks and block VACUUM until someone resolves them, even after
// the client that prepared them is gone.
func preparedTab() plugin.Panel {
	return plugin.Panel{
		Key: "prepared", Label: "Prepared", Icon: plugin.Lucide("hourglass"), Type: plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: "postgresql.activity.prepared"},
		Config: plugin.TableConfig{
			Columns:           preparedColumns(),
			RowActionIDs:      preparedActionIDs(),
			DefaultSort:       &plugin.SortKey{Field: "prepared"},
			EmptyText:         "No prepared transactions. A transaction appears here after PREPARE TRANSACTION and stays until it is committed or rolled back.",
			Exportable:        true,
			RefreshIntervalMs: activityRefreshMs,
		},
	}
}

func listPrepared(rc *plugin.RequestContext) (any, error) {
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, preparedSelect+` ORDER BY p.prepared`, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		r["_id"] = fmt.Sprint(r["gid"])
		r["canResolve"] = !s.opts.ReadOnly && r["allowed"] == true
		delete(r, "allowed")
	}
	return plugin.PageRows(rc, rows)
}

func commitPrepared(rc *plugin.RequestContext) (any, error) {
	return resolvePrepared(rc, "COMMIT PREPARED ")
}

func rollbackPrepared(rc *plugin.RequestContext) (any, error) {
	return resolvePrepared(rc, "ROLLBACK PREPARED ")
}

// resolvePrepared ends a prepared transaction from its own database, the
// only place the server accepts COMMIT or ROLLBACK PREPARED for it.
func resolvePrepared(rc *plugin.RequestContext, command string) (any, error) {
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	gid := rc.ParamOrQuery("gid")
	if strings.TrimSpace(gid) == "" || len(gid) > maxGIDBytes || !utf8.ValidString(gid) || strings.ContainsRune(gid, 0) {
		return nil, fmt.Errorf("%w: gid must name a prepared transaction in at most %d bytes of text", plugin.ErrInvalidInput, maxGIDBytes)
	}
	base, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, base, s.opts.QueryTimeout, `SELECT database, owner, transaction::text AS xid, quote_literal(gid) AS literal FROM pg_prepared_xacts WHERE gid = $1`, []any{gid})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.Explain(plugin.ErrNotFound, "Prepared transaction %q has already been committed or rolled back.", gid)
	}
	found := rows[0]
	database := fmt.Sprint(found["database"])
	rc.AuditDetail("database", database)
	rc.AuditDetail("owner", fmt.Sprint(found["owner"]))
	rc.AuditDetail("xid", fmt.Sprint(found["xid"]))
	pool, err := s.poolFor(rc.Ctx, database)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(rc.Ctx, s.opts.QueryTimeout)
	defer cancel()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, pgErr(err)
	}
	defer conn.Release()
	// The extended protocol runs exactly one statement, whatever the literal.
	if _, err := conn.Conn().PgConn().ExecParams(ctx, command+fmt.Sprint(found["literal"]), nil, nil, nil, nil).Close(); err != nil {
		return nil, pgErr(err)
	}
	return map[string]any{"ok": true}, nil
}
