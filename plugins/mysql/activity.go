package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	activityKind = "activity"
	threadKind   = "thread"

	activityRefreshMs = 5000

	errUnknownThread = 1094
	errNoSuchGrant   = 1141
)

// unsignalableCommands are server-internal threads an operator must never kill.
var unsignalableCommands = map[string]bool{"Daemon": true, "Binlog Dump": true, "Binlog Dump GTID": true}

var unsignalableUsers = map[string]bool{"system user": true, "event_scheduler": true}

func activityRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "mysql.activity.summary", Method: plugin.MethodGet, Path: "/activity/summary", Permission: "mysql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.activity.summary", Handle: activitySummary},
		{ID: "mysql.activity.processlist", Method: plugin.MethodGet, Path: "/activity/processlist", Permission: "mysql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.activity.processlist", Handle: listProcesses},
		{ID: "mysql.activity.thread", Method: plugin.MethodGet, Path: "/activity/processlist/{id}", Permission: "mysql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.activity.thread", Handle: threadDetail},
		{ID: "mysql.activity.lockwaits", Method: plugin.MethodGet, Path: "/activity/lock-waits", Permission: "mysql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.activity.lockwaits", Handle: listLockWaits},
		{ID: "mysql.thread.kill_query", Method: plugin.MethodPost, Path: "/activity/processlist/{id}/kill-query", Permission: "mysql.activity.kill", Risk: plugin.RiskDestructive, AuditEvent: "mysql.thread.kill_query", Handle: killQuery},
		{ID: "mysql.thread.kill_connection", Method: plugin.MethodPost, Path: "/activity/processlist/{id}/kill", Permission: "mysql.activity.kill", Risk: plugin.RiskPrivileged, AuditEvent: "mysql.thread.kill_connection", Handle: killConnection},
		{ID: "mysql.user.grants", Method: plugin.MethodGet, Path: "/users/{host}/{user}/grants", Permission: "mysql.users.read", Risk: plugin.RiskSafe, AuditEvent: "mysql.user.grants", Handle: userGrants},
	}
}

func activityTree() []plugin.TreeGroup {
	return []plugin.TreeGroup{
		{Key: "activity", Label: "Server activity", Icon: plugin.Lucide("activity"), Ref: &plugin.ResourceIdentity{Kind: activityKind, Name: "Server activity", UID: activityKind}},
	}
}

func threadActionIDs() []string {
	return []string{"mysql.thread.kill_query", "mysql.thread.kill_connection"}
}

func activityActions() []plugin.Action {
	canKill := &plugin.Condition{AllOf: []plugin.Rule{{Field: "canKill", Op: plugin.OpEq, Value: true}}}
	params := map[string]string{"id": "${resource.uid}"}
	threadTarget := "${record.id} (${record.user}@${record.host})"
	return []plugin.Action{
		{ID: "mysql.thread.kill_query", Label: "Kill query", Icon: plugin.Lucide("circle-stop"), RouteID: "mysql.thread.kill_query", Params: params, Target: threadTarget, Confirm: true, ConfirmText: "Statements are aborted; connections stay open.", ConfirmTextOne: "The statement is aborted; the connection stays open.", VisibleWhen: canKill, Bulk: true, Noun: &plugin.Noun{One: "connection", Other: "connections"}, Verb: "Kill the running statement of", SuccessText: "Statement killed"},
		{ID: "mysql.thread.kill_connection", Label: "Kill connection", Icon: plugin.Lucide("unplug"), RouteID: "mysql.thread.kill_connection", Params: params, Target: threadTarget, ConfirmPhrase: "${record.id}", Confirm: true, ConfirmText: "Open transactions are rolled back and clients are disconnected.", ConfirmTextOne: "Its open transaction is rolled back and the client is disconnected.", OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}, VisibleWhen: canKill, Bulk: true, Noun: &plugin.Noun{One: "connection", Other: "connections"}},
	}
}

func activityResources() []plugin.ResourceType {
	return []plugin.ResourceType{activityResource(), threadResource()}
}

func activityResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: activityKind, Title: "Server activity",
		List:    plugin.DataSource{RouteID: "mysql.activity.processlist"},
		Columns: processColumns(),
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "Server activity"},
			Tabs: []plugin.Panel{
				{Key: "processlist", Label: "Processlist", Icon: plugin.Lucide("activity"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mysql.activity.processlist"}, Config: processTableConfig()},
				{Key: "lockwaits", Label: "Lock waits", Icon: plugin.Lucide("lock"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mysql.activity.lockwaits"}, Config: lockWaitsTableConfig()},
				{Key: "summary", Label: "Summary", Icon: plugin.Lucide("gauge"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "mysql.activity.summary"}, Config: activitySummaryConfig()},
			},
		},
	}
}

func threadResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: threadKind, Title: "Connections",
		List:    plugin.DataSource{RouteID: "mysql.activity.processlist"},
		Columns: processColumns(),
		Actions: plugin.ResourceActions{Row: threadActionIDs(), Detail: threadActionIDs()},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "Connection ${resource.name}"},
			Tabs: []plugin.Panel{
				{Key: "overview", Label: "Overview", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "mysql.activity.thread", Params: map[string]string{"id": "${resource.uid}"}}, Config: threadDetailConfig()},
			},
		},
	}
}

func processTableConfig() plugin.TableConfig {
	return plugin.TableConfig{
		Columns:           processColumns(),
		Controls:          []plugin.TableControl{{Param: "state", Label: "Hide sleeping", On: "active", Default: "active"}},
		RowActionIDs:      threadActionIDs(),
		EmptyText:         "No running statements. Turn off Hide sleeping to list idle connections too.",
		Exportable:        true,
		RefreshIntervalMs: activityRefreshMs,
	}
}

func commandSeverities() map[string]plugin.Severity {
	return map[string]plugin.Severity{
		"query":   plugin.SeveritySuccess,
		"execute": plugin.SeveritySuccess,
		"sleep":   plugin.SeveritySecondary,
		"killed":  plugin.SeverityDanger,
		"daemon":  plugin.SeverityInfo,
		"connect": plugin.SeverityInfo,
	}
}

// processColumns keeps what a thread is doing (command, time, state) ahead of
// its query text, which yields width first on a narrow panel.
func processColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "id", Label: "ID", Type: plugin.ColumnNumber, Sortable: true, Filterable: true, Width: "6rem"},
		{Key: "command", Label: "Command", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: commandSeverities(), Width: "8rem"},
		{Key: "seconds", Label: "Time", Type: plugin.ColumnDuration, Sortable: true, Filterable: true, Width: "7rem"},
		{Key: "state", Label: "State", Sortable: true, Filterable: true, Width: "12rem"},
		{Key: "query", Label: "Query", Width: "28rem", Priority: plugin.ColumnPriorityLow},
		{Key: "trx_state", Label: "Transaction", Type: plugin.ColumnBadge, Severities: map[string]plugin.Severity{"running": plugin.SeverityInfo, "lock wait": plugin.SeverityWarn, "rolling back": plugin.SeverityDanger, trxNeedsProcess: plugin.SeveritySecondary}, Width: "9rem"},
		{Key: "trx_seconds", Label: "Transaction age", Type: plugin.ColumnDuration, Sortable: true, Filterable: true, Width: "9rem"},
		{Key: "user", Label: "User", Sortable: true, Filterable: true, Width: "9rem"},
		{Key: "host", Label: "Host", Sortable: true, Filterable: true},
		{Key: "db", Label: "Database", Sortable: true, Filterable: true, Width: "9rem"},
	}
}

func lockWaitsTableConfig() plugin.TableConfig {
	return plugin.TableConfig{
		Columns: []plugin.Column{
			{Key: "id", Label: "Blocking ID", Type: plugin.ColumnNumber, Sortable: true, Filterable: true, Width: "8rem"},
			{Key: "waiting", Label: "Waiting", Type: plugin.ColumnNumber, Sortable: true, Filterable: true, Width: "7rem"},
			{Key: "waiting_seconds", Label: "Longest wait", Type: plugin.ColumnDuration, Sortable: true, Filterable: true, Width: "8rem"},
			{Key: "query", Label: "Blocking query", Width: "24rem"},
			{Key: "waiting_ids", Label: "Waiting IDs", Width: "10rem"},
			{Key: "waiting_query", Label: "A waiting query", Width: "24rem"},
			{Key: "locked_table", Label: "Locked table", Sortable: true, Filterable: true},
			{Key: "lock_mode", Label: "Lock mode", Width: "9rem"},
			{Key: "trx_seconds", Label: "Blocking transaction age", Type: plugin.ColumnDuration, Sortable: true, Filterable: true},
		},
		RowActionIDs:      threadActionIDs(),
		EmptyText:         "No transaction is waiting on a row lock.",
		Exportable:        true,
		RefreshIntervalMs: activityRefreshMs,
	}
}

func threadDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		RawToggle: true,
		Sections: []plugin.ObjectDetailSection{
			{Title: "Connection", Fields: []plugin.ObjectDetailField{
				{Key: "id", Label: "ID", Copy: true},
				{Key: "user", Label: "User"},
				{Key: "host", Label: "Host", Copy: true},
				{Key: "db", Label: "Database"},
			}},
			{Title: "Activity", Fields: []plugin.ObjectDetailField{
				{Key: "command", Label: "Command", Type: plugin.ColumnBadge},
				{Key: "seconds", Label: "Time", Type: plugin.ColumnDuration},
				{Key: "state", Label: "State"},
				{Key: "trx_state", Label: "Transaction", Type: plugin.ColumnBadge},
				{Key: "trx_seconds", Label: "Transaction age", Type: plugin.ColumnDuration},
				{Key: "trx_rows_locked", Label: "Rows locked", Type: plugin.ColumnNumber},
				{Key: "trx_rows_modified", Label: "Rows modified", Type: plugin.ColumnNumber},
			}},
			{Title: "Query", Fields: []plugin.ObjectDetailField{
				{Key: "query", Label: "Query", Copy: true},
			}},
		},
	}
}

func activitySummaryConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		Sections: []plugin.ObjectDetailSection{
			{Title: "Connections", Layout: plugin.SectionStats, Fields: []plugin.ObjectDetailField{
				{Key: "usage", Label: "Connections", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{
					UsedKey: "threads_connected", TotalKey: "max_connections", TotalLabel: "connected, max",
					UsedType: plugin.ColumnNumber, TotalType: plugin.ColumnNumber, WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95),
				}},
				{Key: "threads_running", Label: "Running", Type: plugin.ColumnNumber},
				{Key: "max_used_connections", Label: "Peak connected", Type: plugin.ColumnNumber},
				{Key: "aborted_connects", Label: "Aborted connects", Type: plugin.ColumnNumber},
			}},
			{Title: "Server", Fields: []plugin.ObjectDetailField{
				{Key: "version", Label: "Version"},
				{Key: "uptime", Label: "Uptime", Type: plugin.ColumnDuration},
				{Key: "slow_queries", Label: "Slow queries", Type: plugin.ColumnNumber},
				{Key: "questions", Label: "Statements", Type: plugin.ColumnNumber},
			}},
		},
	}
}

func processFilter(state string) (string, error) {
	switch state {
	case "":
		return "", nil
	case "active":
		return ` WHERE p.COMMAND NOT IN ('Sleep', 'Daemon', 'Binlog Dump', 'Binlog Dump GTID') AND p.ID <> CONNECTION_ID()`, nil
	default:
		return "", fmt.Errorf("%w: state must be empty or active", plugin.ErrInvalidInput)
	}
}

func listProcesses(rc *plugin.RequestContext) (any, error) {
	where, err := processFilter(rc.Param("state"))
	if err != nil {
		return nil, err
	}
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(rc.Ctx, s.opts.QueryTimeout)
	defer cancel()
	rows, err := queryProcesses(ctx, s.db, where, `
ORDER BY p.COMMAND = 'Sleep', p.TIME DESC, p.ID`, nil)
	if err != nil {
		return nil, err
	}
	annotateThreads(rows, s.opts.ReadOnly)
	return plugin.PageRows(rc, rows)
}

func threadDetail(rc *plugin.RequestContext) (any, error) {
	id, err := threadParam(rc)
	if err != nil {
		return nil, err
	}
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(rc.Ctx, s.opts.QueryTimeout)
	defer cancel()
	rows, err := queryProcesses(ctx, s.db, ` WHERE p.ID = ?`, "", []any{id})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.Explain(plugin.ErrNotFound, "Connection %d has already ended.", id)
	}
	annotateThreads(rows, s.opts.ReadOnly)
	return rows[0], nil
}

// lockWaitQueries cover MySQL 8 (performance_schema) and MariaDB, which still
// ships information_schema.INNODB_LOCK_WAITS. Rows aggregate per blocking
// thread so selecting rows never targets the same connection twice.
var lockWaitQueries = []string{`
SELECT b.trx_mysql_thread_id AS id, MAX(b.trx_query) AS query,
       MAX(TIMESTAMPDIFF(SECOND, b.trx_started, NOW())) AS trx_seconds,
       COUNT(DISTINCT r.trx_mysql_thread_id) AS waiting,
       GROUP_CONCAT(DISTINCT r.trx_mysql_thread_id ORDER BY r.trx_mysql_thread_id SEPARATOR ', ') AS waiting_ids,
       MAX(TIMESTAMPDIFF(SECOND, r.trx_wait_started, NOW())) AS waiting_seconds,
       MAX(r.trx_query) AS waiting_query,
       GROUP_CONCAT(DISTINCT CONCAT(l.OBJECT_SCHEMA, '.', l.OBJECT_NAME) SEPARATOR ', ') AS locked_table,
       GROUP_CONCAT(DISTINCT l.LOCK_MODE SEPARATOR ', ') AS lock_mode,
       MAX(b.trx_mysql_thread_id = CONNECTION_ID()) AS own
FROM performance_schema.data_lock_waits w
JOIN information_schema.INNODB_TRX b ON b.trx_id = w.BLOCKING_ENGINE_TRANSACTION_ID
JOIN information_schema.INNODB_TRX r ON r.trx_id = w.REQUESTING_ENGINE_TRANSACTION_ID
JOIN performance_schema.data_locks l ON l.ENGINE_LOCK_ID = w.REQUESTING_ENGINE_LOCK_ID
GROUP BY b.trx_mysql_thread_id
ORDER BY waiting_seconds DESC`, `
SELECT b.trx_mysql_thread_id AS id, MAX(b.trx_query) AS query,
       MAX(TIMESTAMPDIFF(SECOND, b.trx_started, NOW())) AS trx_seconds,
       COUNT(DISTINCT r.trx_mysql_thread_id) AS waiting,
       GROUP_CONCAT(DISTINCT r.trx_mysql_thread_id ORDER BY r.trx_mysql_thread_id SEPARATOR ', ') AS waiting_ids,
       MAX(TIMESTAMPDIFF(SECOND, r.trx_wait_started, NOW())) AS waiting_seconds,
       MAX(r.trx_query) AS waiting_query,
       GROUP_CONCAT(DISTINCT l.lock_table SEPARATOR ', ') AS locked_table,
       GROUP_CONCAT(DISTINCT l.lock_mode SEPARATOR ', ') AS lock_mode,
       MAX(b.trx_mysql_thread_id = CONNECTION_ID()) AS own
FROM information_schema.INNODB_LOCK_WAITS w
JOIN information_schema.INNODB_TRX b ON b.trx_id = w.blocking_trx_id
JOIN information_schema.INNODB_TRX r ON r.trx_id = w.requesting_trx_id
JOIN information_schema.INNODB_LOCKS l ON l.lock_id = w.requested_lock_id
GROUP BY b.trx_mysql_thread_id
ORDER BY waiting_seconds DESC`}

func listLockWaits(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryLockWaits(rc.Ctx, s)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		id := intValue(r["id"])
		r["_id"] = strconv.FormatInt(id, 10)
		r[plugin.RowRef] = threadRef(id)
		r["canKill"] = !s.opts.ReadOnly && !truthy(r["own"])
		delete(r, "own")
	}
	return plugin.PageRows(rc, rows)
}

// queryLockWaits tries each server flavour's lock tables. Only a missing
// table moves on to the next flavour; any other failure (a privilege the
// account lacks) is the real answer and is reported as is.
func queryLockWaits(ctx context.Context, s *Session) ([]plugin.TableRow, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.QueryTimeout)
	defer cancel()
	var firstErr error
	for _, q := range lockWaitQueries {
		rows, err := rawRows(ctx, s.db, q, nil)
		if err == nil {
			return rows, nil
		}
		if !missingTable(err) {
			return nil, mysqlErr(err)
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return nil, mysqlErr(firstErr)
}

var summaryStatus = map[string]string{
	"Threads_connected":    "threads_connected",
	"Threads_running":      "threads_running",
	"Max_used_connections": "max_used_connections",
	"Aborted_connects":     "aborted_connects",
	"Uptime":               "uptime",
	"Slow_queries":         "slow_queries",
	"Questions":            "questions",
}

func activitySummary(rc *plugin.RequestContext) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, s, `SHOW GLOBAL STATUS WHERE Variable_name IN ('Threads_connected', 'Threads_running', 'Max_used_connections', 'Aborted_connects', 'Uptime', 'Slow_queries', 'Questions')`, nil)
	if err != nil {
		return nil, err
	}
	out := plugin.TableRow{}
	for _, r := range rows {
		if key, ok := summaryStatus[fmt.Sprint(r["Variable_name"])]; ok {
			n, _ := strconv.ParseInt(fmt.Sprint(r["Value"]), 10, 64)
			out[key] = n
		}
	}
	vars, err := queryRows(rc.Ctx, s, `SELECT @@max_connections AS max_connections, VERSION() AS version`, nil)
	if err != nil {
		return nil, err
	}
	if len(vars) > 0 {
		maxConns := intValue(vars[0]["max_connections"])
		out["max_connections"] = maxConns
		out["version"] = vars[0]["version"]
		if maxConns > 0 {
			out["usage"] = float64(intValue(out["threads_connected"])) * 100 / float64(maxConns)
		}
	}
	return out, nil
}

func killQuery(rc *plugin.RequestContext) (any, error) {
	return killThread(rc, "KILL QUERY ")
}

func killConnection(rc *plugin.RequestContext) (any, error) {
	return killThread(rc, "KILL CONNECTION ")
}

// killThread runs a fixed KILL verb against a validated numeric id on one
// pinned connection, so the own-connection check and the kill see the same
// CONNECTION_ID().
func killThread(rc *plugin.RequestContext, verb string) (any, error) {
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	id, err := threadParam(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(rc.Ctx, s.opts.QueryTimeout)
	defer cancel()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, mysqlErr(err)
	}
	defer func() { _ = conn.Close() }()
	rows, err := queryProcesses(ctx, conn, ` WHERE p.ID = ? AND p.ID <> CONNECTION_ID()`, "", []any{id})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.Explain(plugin.ErrNotFound, "Connection %d has already ended or cannot be killed.", id)
	}
	if unsignalableUsers[fmt.Sprint(rows[0]["user"])] || unsignalableCommands[fmt.Sprint(rows[0]["command"])] {
		return nil, plugin.Explain(plugin.ErrForbidden, "Connection %d is a server thread and cannot be killed.", id)
	}
	if _, err := conn.ExecContext(ctx, verb+strconv.FormatUint(id, 10)); err != nil {
		var me *mysqldriver.MySQLError
		if errors.As(err, &me) && me.Number == errUnknownThread {
			return nil, plugin.Explain(plugin.ErrNotFound, "Connection %d has already ended.", id)
		}
		return nil, mysqlErr(err)
	}
	return actionResult{OK: true}, nil
}

func threadParam(rc *plugin.RequestContext) (uint64, error) {
	id, err := strconv.ParseUint(strings.TrimSpace(rc.Param("id")), 10, 64)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("%w: id must be a positive connection id", plugin.ErrInvalidInput)
	}
	return id, nil
}

func annotateThreads(rows []plugin.TableRow, readOnly bool) {
	for _, r := range rows {
		id := intValue(r["id"])
		r["_id"] = strconv.FormatInt(id, 10)
		r[plugin.RowRef] = threadRef(id)
		r["canKill"] = !readOnly && !truthy(r["own"]) &&
			!unsignalableUsers[fmt.Sprint(r["user"])] && !unsignalableCommands[fmt.Sprint(r["command"])]
		delete(r, "own")
	}
}

func threadRef(id int64) plugin.ResourceIdentity {
	s := strconv.FormatInt(id, 10)
	return plugin.ResourceIdentity{Kind: threadKind, Name: s, UID: s}
}

func truthy(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case nil:
		return false
	}
	return intValue(v) != 0
}

func intValue(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int32:
		return int64(n)
	case int:
		return int64(n)
	case uint64:
		return int64(n)
	case float64:
		return int64(n)
	}
	i, _ := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	return i
}

func userGrants(rc *plugin.RequestContext) (any, error) {
	user := strings.TrimSpace(rc.Param("user"))
	host := strings.TrimSpace(rc.Param("host"))
	if user == "" || host == "" {
		return nil, fmt.Errorf("%w: user and host are required", plugin.ErrInvalidInput)
	}
	s, err := mysqlSession(rc)
	if err != nil {
		return nil, err
	}
	grants, err := showGrants(rc.Ctx, s, user, host)
	if err != nil {
		return nil, err
	}
	rows := make([]plugin.TableRow, 0, len(grants))
	for i, g := range grants {
		rows = append(rows, plugin.TableRow{"_id": strconv.Itoa(i), "grant": g})
	}
	return plugin.PageRows(rc, rows)
}

// showGrants quotes the account for the pinned connection's sql_mode, since
// SHOW GRANTS FOR does not accept placeholders.
func showGrants(ctx context.Context, s *Session, user, host string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.QueryTimeout)
	defer cancel()
	var out []string
	err := withLiterals(ctx, s.db, func(conn *sql.Conn, quote func(string) string) error {
		rows, err := conn.QueryContext(ctx, "SHOW GRANTS FOR "+quote(user)+"@"+quote(host))
		if err != nil {
			return grantErr(err, user, host)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var g string
			if err := rows.Scan(&g); err != nil {
				return mysqlErr(err)
			}
			out = append(out, g)
		}
		if err := rows.Err(); err != nil {
			return grantErr(err, user, host)
		}
		return nil
	})
	return out, err
}

// grantErr maps "no such grant", which MariaDB reports while reading rows and
// MySQL when the statement runs, to not found.
func grantErr(err error, user, host string) error {
	var me *mysqldriver.MySQLError
	if errors.As(err, &me) && me.Number == errNoSuchGrant {
		return fmt.Errorf("%w: account %s@%s does not exist", plugin.ErrNotFound, user, host)
	}
	return mysqlErr(err)
}
