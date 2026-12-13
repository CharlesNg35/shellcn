package postgresql

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	activityKind = "activity"
	sessionKind  = "session"

	activityRefreshMs = 5000
)

// signalableBackends are the backend types an operator may cancel or
// terminate; server processes (checkpointer, walwriter, …) are never offered.
var signalableBackends = map[string]bool{"client backend": true, "autovacuum worker": true}

func activityRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "postgresql.activity.summary", Method: plugin.MethodGet, Path: "/activity/summary", Permission: "postgresql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.activity.summary", Handle: activitySummary},
		{ID: "postgresql.activity.sessions", Method: plugin.MethodGet, Path: "/activity/sessions", Permission: "postgresql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.activity.sessions", Handle: listSessions},
		{ID: "postgresql.activity.session", Method: plugin.MethodGet, Path: "/activity/sessions/{pid}", Permission: "postgresql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.activity.session", Handle: sessionDetail},
		{ID: "postgresql.activity.session.locks", Method: plugin.MethodGet, Path: "/activity/sessions/{pid}/locks", Permission: "postgresql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.activity.session.locks", Handle: sessionLocks},
		{ID: "postgresql.activity.blocking", Method: plugin.MethodGet, Path: "/activity/blocking", Permission: "postgresql.activity.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.activity.blocking", Handle: listBlocking},
		{ID: "postgresql.session.cancel", Method: plugin.MethodPost, Path: "/activity/sessions/{pid}/cancel", Permission: "postgresql.activity.signal", Risk: plugin.RiskDestructive, AuditEvent: "postgresql.session.cancel", Handle: cancelSession},
		{ID: "postgresql.session.terminate", Method: plugin.MethodPost, Path: "/activity/sessions/{pid}/terminate", Permission: "postgresql.activity.signal", Risk: plugin.RiskPrivileged, AuditEvent: "postgresql.session.terminate", Handle: terminateSession},
	}
}

func activityTree() []plugin.TreeGroup {
	return []plugin.TreeGroup{
		{Key: "activity", Label: "Server activity", Icon: plugin.Lucide("activity"), Ref: &plugin.ResourceIdentity{Kind: activityKind, Name: "Server activity", UID: activityKind}},
		{Key: "roles", Label: "Roles", Icon: plugin.Lucide("users"), ResourceKind: roleKind},
	}
}

func activityActions() []plugin.Action {
	canSignal := &plugin.Condition{AllOf: []plugin.Rule{{Field: "canSignal", Op: plugin.OpEq, Value: true}}}
	params := map[string]string{"pid": "${resource.uid}"}
	sessionTarget := "${record.pid} (${record.user})"
	return []plugin.Action{
		{ID: "postgresql.session.cancel", Label: "Cancel query", Icon: plugin.Lucide("circle-stop"), RouteID: "postgresql.session.cancel", Params: params, Target: sessionTarget, Confirm: true, ConfirmText: "Open transactions are rolled back; sessions stay connected.", ConfirmTextOne: "Its open transaction is rolled back; the session stays connected.", VisibleWhen: canSignal, Bulk: true, Noun: &plugin.Noun{One: "session", Other: "sessions"}, Verb: "Cancel the running query of"},
		{ID: "postgresql.session.terminate", Label: "Terminate session", Icon: plugin.Lucide("unplug"), RouteID: "postgresql.session.terminate", Params: params, Target: sessionTarget, ConfirmPhrase: "${record.pid}", Confirm: true, ConfirmText: "Backends are killed, open transactions are rolled back and clients are disconnected.", ConfirmTextOne: "The backend is killed, its open transaction is rolled back and the client is disconnected.", VisibleWhen: canSignal, Bulk: true, Noun: &plugin.Noun{One: "session", Other: "sessions"}},
	}
}

func activityResources() []plugin.ResourceType {
	return []plugin.ResourceType{activityResource(), sessionResource(), roleResource()}
}

func sessionActionIDs() []string {
	return []string{"postgresql.session.cancel", "postgresql.session.terminate"}
}

func activityResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: activityKind, Title: "Server activity",
		List:    plugin.DataSource{RouteID: "postgresql.activity.sessions"},
		Columns: sessionColumns(),
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "Server activity"},
			Tabs: []plugin.Panel{
				{Key: "active", Label: "Active sessions", Icon: plugin.Lucide("activity"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "postgresql.activity.sessions", Params: map[string]string{"state": "active"}}, Config: sessionsTableConfig("No active sessions. Idle connections are listed under All sessions.")},
				{Key: "sessions", Label: "All sessions", Icon: plugin.Lucide("list"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "postgresql.activity.sessions"}, Config: sessionsTableConfig("No sessions visible.")},
				{Key: "blocking", Label: "Blocking", Icon: plugin.Lucide("lock"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "postgresql.activity.blocking"}, Config: blockingTableConfig()},
				{Key: "summary", Label: "Summary", Icon: plugin.Lucide("gauge"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "postgresql.activity.summary"}, Config: activitySummaryConfig()},
			},
		},
	}
}

func sessionResource() plugin.ResourceType {
	pid := map[string]string{"pid": "${resource.uid}"}
	return plugin.ResourceType{
		Kind: sessionKind, Title: "Sessions",
		List:    plugin.DataSource{RouteID: "postgresql.activity.sessions"},
		Columns: sessionColumns(),
		Actions: plugin.ResourceActions{Row: sessionActionIDs(), Detail: sessionActionIDs()},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "Session ${resource.name}"},
			Tabs: []plugin.Panel{
				{Key: "overview", Label: "Overview", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "postgresql.activity.session", Params: pid}, Config: sessionDetailConfig()},
				{Key: "locks", Label: "Locks", Icon: plugin.Lucide("lock"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "postgresql.activity.session.locks", Params: pid}, Config: plugin.TableConfig{Columns: lockColumns(), EmptyText: "This session holds or waits on no locks.", Exportable: true, RefreshIntervalMs: activityRefreshMs}},
			},
		},
	}
}

func sessionsTableConfig(empty string) plugin.TableConfig {
	return plugin.TableConfig{Columns: sessionColumns(), RowActionIDs: sessionActionIDs(), EmptyText: empty, Exportable: true, RefreshIntervalMs: activityRefreshMs}
}

func blockingTableConfig() plugin.TableConfig {
	return plugin.TableConfig{
		Columns: []plugin.Column{
			{Key: "pid", Label: "Blocking PID", Type: plugin.ColumnNumber, Sortable: true, Filterable: true, Width: "8rem"},
			{Key: "waiting", Label: "Waiting", Type: plugin.ColumnNumber, Sortable: true, Filterable: true, Width: "7rem"},
			{Key: "waiting_seconds", Label: "Longest wait", Type: plugin.ColumnDuration, Sortable: true, Filterable: true, Width: "8rem"},
			{Key: "query", Label: "Blocking query", Width: "24rem"},
			{Key: "waiting_pids", Label: "Waiting PIDs", Width: "10rem"},
			{Key: "waiting_query", Label: "Longest waiting query", Width: "24rem"},
			{Key: "state", Label: "Blocking state", Type: plugin.ColumnBadge, Severities: stateSeverities(), Width: "11rem"},
			{Key: "user", Label: "Blocking user", Sortable: true, Filterable: true, Width: "9rem"},
		},
		RowActionIDs:      sessionActionIDs(),
		EmptyText:         "No session is waiting on a lock.",
		Exportable:        true,
		RefreshIntervalMs: activityRefreshMs,
	}
}

func stateSeverities() map[string]plugin.Severity {
	return map[string]plugin.Severity{
		"active":                        plugin.SeveritySuccess,
		"idle":                          plugin.SeveritySecondary,
		"idle in transaction":           plugin.SeverityWarn,
		"idle in transaction (aborted)": plugin.SeverityDanger,
		"fastpath function call":        plugin.SeverityInfo,
		"disabled":                      plugin.SeverityInfo,
	}
}

func sessionColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "pid", Label: "PID", Type: plugin.ColumnNumber, Sortable: true, Filterable: true, Width: "6rem"},
		{Key: "state", Label: "State", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: stateSeverities(), Width: "11rem"},
		{Key: "query_seconds", Label: "Running for", Type: plugin.ColumnDuration, Sortable: true, Filterable: true, Width: "8rem"},
		{Key: "query", Label: "Query", Width: "28rem"},
		{Key: "wait", Label: "Waiting on", Sortable: true, Filterable: true, Width: "12rem"},
		{Key: "blocked_by", Label: "Blocked by", Width: "8rem"},
		{Key: "blocking", Label: "Blocking", Type: plugin.ColumnNumber, Sortable: true, Filterable: true, Width: "7rem"},
		{Key: "xact_seconds", Label: "Transaction age", Type: plugin.ColumnDuration, Sortable: true, Filterable: true, Width: "9rem"},
		{Key: "user", Label: "User", Sortable: true, Filterable: true, Width: "9rem"},
		{Key: "database", Label: "Database", Sortable: true, Filterable: true, Width: "9rem"},
		{Key: "application", Label: "Application", Sortable: true, Filterable: true},
		{Key: "client", Label: "Client", Sortable: true, Filterable: true},
		{Key: "backend_type", Label: "Backend", Sortable: true, Filterable: true},
		{Key: "backend_start", Label: "Connected", Type: plugin.ColumnRelativeTime, Sortable: true, Filterable: true},
	}
}

func lockColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "locktype", Label: "Lock type", Sortable: true, Filterable: true},
		{Key: "mode", Label: "Mode", Sortable: true, Filterable: true},
		{Key: "granted", Label: "Granted", Type: plugin.ColumnBool},
		{Key: "relation", Label: "Relation", Sortable: true, Filterable: true},
		{Key: "database", Label: "Database"},
		{Key: "transaction", Label: "Transaction"},
		{Key: "waitstart", Label: "Waiting since", Type: plugin.ColumnRelativeTime},
	}
}

func sessionDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		RawToggle: true,
		Sections: []plugin.ObjectDetailSection{
			{Title: "Session", Fields: []plugin.ObjectDetailField{
				{Key: "pid", Label: "PID", Copy: true},
				{Key: "user", Label: "User"},
				{Key: "database", Label: "Database"},
				{Key: "application", Label: "Application"},
				{Key: "client", Label: "Client", Copy: true},
				{Key: "backend_type", Label: "Backend"},
				{Key: "backend_start", Label: "Connected", Type: plugin.ColumnDateTime},
			}},
			{Title: "Activity", Fields: []plugin.ObjectDetailField{
				{Key: "state", Label: "State", Type: plugin.ColumnBadge},
				{Key: "query_seconds", Label: "Running for", Type: plugin.ColumnDuration},
				{Key: "xact_seconds", Label: "Transaction age", Type: plugin.ColumnDuration},
				{Key: "state_change", Label: "State changed", Type: plugin.ColumnDateTime},
				{Key: "wait", Label: "Waiting on"},
				{Key: "blocked_by", Label: "Blocked by"},
				{Key: "blocking", Label: "Blocking", Type: plugin.ColumnNumber},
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
				{Key: "usage", Label: "Client sessions", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{
					UsedKey: "total", TotalKey: "max_connections", TotalLabel: "sessions, max",
					UsedType: plugin.ColumnNumber, TotalType: plugin.ColumnNumber, WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95),
				}},
				{Key: "active", Label: "Active", Type: plugin.ColumnNumber},
				{Key: "idle", Label: "Idle", Type: plugin.ColumnNumber},
				{Key: "idle_in_transaction", Label: "Idle in transaction", Type: plugin.ColumnNumber},
				{Key: "waiting_on_locks", Label: "Waiting on locks", Type: plugin.ColumnNumber},
			}},
			{Title: "Longest running", Layout: plugin.SectionStats, Fields: []plugin.ObjectDetailField{
				{Key: "longest_query_seconds", Label: "Query", Type: plugin.ColumnDuration, EmptyText: "None running"},
				{Key: "longest_xact_seconds", Label: "Transaction", Type: plugin.ColumnDuration, EmptyText: "None open"},
			}},
		},
	}
}

var sessionSelect = `
SELECT a.pid, a.usename AS "user", a.datname AS database, a.application_name AS application,
       CASE WHEN a.client_addr IS NOT NULL THEN host(a.client_addr) || ':' || a.client_port
            WHEN a.client_port = -1 THEN 'local socket' END AS client,
       a.backend_type, a.state,
       CASE WHEN a.wait_event IS NOT NULL THEN a.wait_event_type || ': ' || a.wait_event END AS wait,
       CASE WHEN a.wait_event_type = 'Lock' THEN array_to_string(pg_blocking_pids(a.pid), ', ') END AS blocked_by,
       CASE WHEN a.state = 'active' THEN EXTRACT(EPOCH FROM clock_timestamp() - a.query_start)::float8 END AS query_seconds,
       EXTRACT(EPOCH FROM clock_timestamp() - a.xact_start)::float8 AS xact_seconds,
       a.backend_start, a.state_change, a.query,
       a.pid = pg_backend_pid() AS own, ` + signalAllowed("a") + ` AS allowed
FROM pg_stat_activity a`

// signalAllowed is the server's own rule for pg_cancel_backend and
// pg_terminate_backend: superusers may signal anyone; others only non-superuser
// backends of a role whose privileges they inherit, or any with
// pg_signal_backend.
func signalAllowed(alias string) string {
	return `(COALESCE((SELECT r.rolsuper FROM pg_roles r WHERE r.rolname = current_user), false)
        OR (` + alias + `.usesysid IS NOT NULL
            AND NOT COALESCE((SELECT t.rolsuper FROM pg_roles t WHERE t.oid = ` + alias + `.usesysid), false)
            AND (pg_has_role(current_user, ` + alias + `.usesysid, 'USAGE') OR pg_has_role(current_user, 'pg_signal_backend', 'USAGE'))))`
}

func sessionFilter(state string) (string, error) {
	switch state {
	case "":
		return "", nil
	case "active":
		return ` WHERE a.backend_type = 'client backend' AND a.state IS DISTINCT FROM 'idle' AND a.pid <> pg_backend_pid()`, nil
	default:
		return "", fmt.Errorf("%w: state must be empty or active", plugin.ErrInvalidInput)
	}
}

func listSessions(rc *plugin.RequestContext) (any, error) {
	where, err := sessionFilter(rc.ParamOrQuery("state"))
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
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, sessionSelect+where+`
ORDER BY (a.state = 'active') DESC NULLS LAST, a.query_start NULLS LAST, a.pid`, nil)
	if err != nil {
		return nil, err
	}
	annotateSessions(rows, s.opts.ReadOnly)
	return plugin.PageRows(rc, rows)
}

func sessionDetail(rc *plugin.RequestContext) (any, error) {
	pid, err := pidParam(rc)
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
SELECT d.*, (SELECT count(*) FROM pg_stat_activity w
             WHERE w.wait_event_type = 'Lock' AND d.pid = ANY(pg_blocking_pids(w.pid))) AS blocking_count
FROM (`+sessionSelect+` WHERE a.pid = $1) d`, []any{pid})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.Explain(plugin.ErrNotFound, "Session %d has already ended.", pid)
	}
	annotateSessions(rows, s.opts.ReadOnly)
	return rows[0], nil
}

func sessionLocks(rc *plugin.RequestContext) (any, error) {
	pid, err := pidParam(rc)
	if err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT l.locktype, l.mode, l.granted,
       COALESCE(c.relname, l.relation::text) AS relation,
       d.datname AS database,
       COALESCE(l.transactionid::text, l.virtualxid) AS transaction,
       (to_jsonb(l)->>'waitstart')::timestamptz AS waitstart
FROM pg_locks l
LEFT JOIN pg_class c ON c.oid = l.relation
LEFT JOIN pg_database d ON d.oid = l.database
WHERE l.pid = $1
ORDER BY l.granted, l.locktype, l.mode`, []any{pid})
	if err != nil {
		return nil, err
	}
	for i, r := range rows {
		r["_id"] = strconv.Itoa(i)
	}
	return plugin.PageRows(rc, rows)
}

func listBlocking(rc *plugin.RequestContext) (any, error) {
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	pool, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT b.pid, b.usename AS "user", b.state, b.query, b.backend_type,
       count(*) AS waiting,
       string_agg(w.pid::text, ', ' ORDER BY w.pid) AS waiting_pids,
       max(EXTRACT(EPOCH FROM clock_timestamp() - ws.since))::float8 AS waiting_seconds,
       (array_agg(w.query ORDER BY ws.since))[1] AS waiting_query,
       b.pid = pg_backend_pid() AS own, `+signalAllowed("b")+` AS allowed
FROM pg_stat_activity w
CROSS JOIN LATERAL (
  SELECT COALESCE((SELECT min((to_jsonb(l)->>'waitstart')::timestamptz) FROM pg_locks l WHERE l.pid = w.pid AND NOT l.granted), w.state_change) AS since
) AS ws
CROSS JOIN LATERAL (SELECT DISTINCT unnest(pg_blocking_pids(w.pid)) AS pid) AS blocker
JOIN pg_stat_activity b ON b.pid = blocker.pid
WHERE w.wait_event_type = 'Lock'
GROUP BY b.pid, b.usename, b.state, b.query, b.backend_type, b.usesysid
ORDER BY waiting_seconds DESC NULLS LAST, b.pid`, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		pid := intValue(r["pid"])
		r["_id"] = strconv.FormatInt(pid, 10)
		r[plugin.RowRef] = sessionRef(pid)
		r["canSignal"] = canSignal(r, s.opts.ReadOnly)
		delete(r, "own")
		delete(r, "allowed")
	}
	return plugin.PageRows(rc, rows)
}

func activitySummary(rc *plugin.RequestContext) (any, error) {
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	pool, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT count(*) AS total,
       current_setting('max_connections')::int AS max_connections,
       round(100.0 * count(*) / current_setting('max_connections')::int, 1)::float8 AS usage,
       count(*) FILTER (WHERE a.state = 'active') AS active,
       count(*) FILTER (WHERE a.state = 'idle') AS idle,
       count(*) FILTER (WHERE a.state LIKE 'idle in transaction%') AS idle_in_transaction,
       count(*) FILTER (WHERE a.wait_event_type = 'Lock') AS waiting_on_locks,
       EXTRACT(EPOCH FROM max(clock_timestamp() - a.query_start) FILTER (WHERE a.state = 'active' AND a.pid <> pg_backend_pid()))::float8 AS longest_query_seconds,
       EXTRACT(EPOCH FROM max(clock_timestamp() - a.xact_start) FILTER (WHERE a.pid <> pg_backend_pid()))::float8 AS longest_xact_seconds
FROM pg_stat_activity a
WHERE a.backend_type = 'client backend'`, nil)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.ErrNotFound
	}
	return rows[0], nil
}

func cancelSession(rc *plugin.RequestContext) (any, error) {
	return signalSession(rc, "pg_cancel_backend")
}

func terminateSession(rc *plugin.RequestContext) (any, error) {
	return signalSession(rc, "pg_terminate_backend")
}

// signalSession runs a fixed backend-signal function; fn is never user input.
func signalSession(rc *plugin.RequestContext, fn string) (any, error) {
	s, err := pgSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	pid, err := pidParam(rc)
	if err != nil {
		return nil, err
	}
	pool, err := s.poolFor(rc.Ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := queryRows(rc.Ctx, pool, s.opts.QueryTimeout, `
SELECT `+fn+`(a.pid) AS signalled
FROM pg_stat_activity a
WHERE a.pid = $1 AND a.backend_type = ANY($2) AND a.pid <> pg_backend_pid()`, []any{pid, signalableBackendList()})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, plugin.Explain(plugin.ErrNotFound, "Session %d has already ended or cannot be signalled.", pid)
	}
	if ok, _ := rows[0]["signalled"].(bool); !ok {
		return nil, plugin.Explain(plugin.ErrForbidden, "The server refused to signal session %d.", pid)
	}
	return actionResult{OK: true}, nil
}

func signalableBackendList() []string {
	out := make([]string, 0, len(signalableBackends))
	for k := range signalableBackends {
		out = append(out, k)
	}
	return out
}

func pidParam(rc *plugin.RequestContext) (int64, error) {
	pid, err := strconv.ParseInt(strings.TrimSpace(rc.ParamOrQuery("pid")), 10, 32)
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("%w: pid must be a positive backend process id", plugin.ErrInvalidInput)
	}
	return pid, nil
}

// annotateSessions adds identity, navigation and gating fields, and counts how
// many sessions each backend blocks so a lock pile-up's root stands out.
func annotateSessions(rows []plugin.TableRow, readOnly bool) {
	blocking := map[int64]int{}
	for _, r := range rows {
		for _, part := range strings.Split(fmt.Sprint(r["blocked_by"]), ",") {
			if pid, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil {
				blocking[pid]++
			}
		}
	}
	for _, r := range rows {
		pid := intValue(r["pid"])
		r["_id"] = strconv.FormatInt(pid, 10)
		r[plugin.RowRef] = sessionRef(pid)
		r["blocking"] = blocking[pid]
		if n, ok := r["blocking_count"]; ok {
			r["blocking"] = intValue(n)
			delete(r, "blocking_count")
		}
		r["canSignal"] = canSignal(r, readOnly)
		if s, ok := r["blocked_by"].(string); ok && s == "" {
			r["blocked_by"] = nil
		}
		delete(r, "own")
		delete(r, "allowed")
	}
}

func canSignal(r plugin.TableRow, readOnly bool) bool {
	if readOnly {
		return false
	}
	if own, _ := r["own"].(bool); own {
		return false
	}
	if allowed, ok := r["allowed"]; ok && allowed != true {
		return false
	}
	return signalableBackends[fmt.Sprint(r["backend_type"])]
}

func sessionRef(pid int64) plugin.ResourceIdentity {
	id := strconv.FormatInt(pid, 10)
	return plugin.ResourceIdentity{Kind: sessionKind, Name: id, UID: id}
}

func intValue(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	}
	i, _ := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	return i
}
