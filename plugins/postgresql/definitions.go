package postgresql

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func definitionRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "postgresql.view.source", Method: plugin.MethodGet, Path: "/views/{schema}/{table}/source", Permission: "postgresql.views.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.view.source", Handle: viewSource},
		{ID: "postgresql.view.replace", Method: plugin.MethodPut, Path: "/views/{schema}/{table}/source", Permission: "postgresql.views.write", Risk: plugin.RiskWrite, AuditEvent: "postgresql.view.replace", Handle: replaceView},
		{ID: "postgresql.function.source", Method: plugin.MethodGet, Path: "/functions/{oid}/source", Permission: "postgresql.functions.read", Risk: plugin.RiskSafe, AuditEvent: "postgresql.function.source", Handle: functionSource},
		{ID: "postgresql.function.replace", Method: plugin.MethodPut, Path: "/functions/{oid}/source", Permission: "postgresql.functions.write", Risk: plugin.RiskPrivileged, AuditEvent: "postgresql.function.replace", Handle: replaceFunction},
	}
}

func definitionEditor(save string, params map[string]string) plugin.CodeEditorConfig {
	return plugin.CodeEditorConfig{
		Language:     "postgresql",
		SaveRouteID:  save,
		SaveMethod:   plugin.MethodPut,
		SaveParams:   params,
		OriginalKey:  "original",
		RefreshField: "content",
		SaveToast:    &plugin.SaveToast{Summary: "Definition saved"},
	}
}

func viewDefinitionTab() plugin.Panel {
	return plugin.Panel{
		Key: "definition", Label: "Definition", Icon: plugin.Lucide("code"), Type: plugin.PanelCodeEditor,
		Source: &plugin.DataSource{RouteID: "postgresql.view.source", Params: tableParams()},
		Config: definitionEditor("postgresql.view.replace", tableParams()),
	}
}

func functionDefinitionTab() plugin.Panel {
	params := map[string]string{"oid": "${resource.uid}", "database": "${resource.scope}"}
	return plugin.Panel{
		Key: "definition", Label: "Definition", Icon: plugin.Lucide("code"), Type: plugin.PanelCodeEditor,
		Source: &plugin.DataSource{RouteID: "postgresql.function.source", Params: params},
		Config: definitionEditor("postgresql.function.replace", params),
	}
}

type sourceSave struct {
	Content  string `json:"content" validate:"required"`
	Original string `json:"original"`
	Force    bool   `json:"force"`
}

type sourceSaved struct {
	OK      bool   `json:"ok"`
	Content string `json:"content"`
}

var errChangedSinceOpened = fmt.Errorf("%w: the definition changed since it was opened; reload it, or overwrite the change", plugin.ErrConflict)

type viewState struct {
	kind    string
	body    string
	options []string
}

func readView(ctx context.Context, pool *pgxpool.Pool, schema, name string) (viewState, error) {
	var v viewState
	err := pool.QueryRow(ctx, `
SELECT c.relkind::text, pg_get_viewdef(c.oid, true), coalesce(c.reloptions, '{}')
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relname = $2 AND c.relkind IN ('v', 'm')`, schema, name).Scan(&v.kind, &v.body, &v.options)
	if err != nil {
		return viewState{}, pgErr(err)
	}
	return v, nil
}

func viewSource(rc *plugin.RequestContext) (any, error) {
	schema, name, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	_, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	v, err := readView(rc.Ctx, pool, schema, name)
	if err != nil {
		return nil, err
	}
	return viewScript(schema, name, v.kind, v.body), nil
}

// viewBody returns the query of an edited view script. The editor replaces
// the view it was opened on, so the script must keep that view's header.
func viewBody(content, schema, name string) (string, error) {
	// Keywords match in any case; the quoted name must match exactly, as "V"
	// and "v" are different views.
	keywords := `(?i:CREATE\s+OR\s+REPLACE\s+VIEW)\s+`
	head := regexp.MustCompile(`(?s)^\s*` + keywords + regexp.QuoteMeta(sqldb.Qualified(schema, name)) + `\s+(?i:AS)\s`)
	loc := head.FindStringIndex(content)
	if loc == nil {
		return "", fmt.Errorf("%w: keep the first line, CREATE OR REPLACE VIEW %s AS: this editor changes only this view's query; rename or create views from the SQL console", plugin.ErrInvalidInput, sqldb.Qualified(schema, name))
	}
	body := strings.TrimSpace(content[loc[1]:])
	body = strings.TrimSpace(strings.TrimSuffix(body, ";"))
	if body == "" {
		return "", fmt.Errorf("%w: the view needs a query", plugin.ErrInvalidInput)
	}
	return body, nil
}

var reloptionKey = regexp.MustCompile(`^[a-z_]+$`)

// withOptions keeps the view's storage options: a replace without them
// would reset them.
func withOptions(options []string) (string, error) {
	if len(options) == 0 {
		return "", nil
	}
	parts := make([]string, 0, len(options))
	for _, opt := range options {
		key, value, ok := strings.Cut(opt, "=")
		if !ok || !reloptionKey.MatchString(key) {
			return "", fmt.Errorf("%w: unexpected view option %q", plugin.ErrUnavailable, opt)
		}
		parts = append(parts, key+" = '"+strings.ReplaceAll(value, "'", "''")+"'")
	}
	return " WITH (" + strings.Join(parts, ", ") + ")", nil
}

func replaceView(rc *plugin.RequestContext) (any, error) {
	schema, name, err := tableIdent(rc)
	if err != nil {
		return nil, err
	}
	var req sourceSave
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	v, err := readView(rc.Ctx, pool, schema, name)
	if err != nil {
		return nil, err
	}
	if v.kind == "m" {
		return nil, fmt.Errorf("%w: a materialized view cannot be replaced in place; drop it and create it again from the SQL console", plugin.ErrInvalidInput)
	}
	if !req.Force && req.Original != viewScript(schema, name, v.kind, v.body) {
		return nil, errChangedSinceOpened
	}
	body, err := viewBody(req.Content, schema, name)
	if err != nil {
		return nil, err
	}
	options, err := withOptions(v.options)
	if err != nil {
		return nil, err
	}
	stmt := "CREATE OR REPLACE VIEW " + sqldb.Qualified(schema, name) + options + " AS " + body
	if err := execOne(rc.Ctx, pool, stmt); err != nil {
		return nil, err
	}
	after, err := readView(rc.Ctx, pool, schema, name)
	if err != nil {
		return nil, err
	}
	return sourceSaved{OK: true, Content: viewScript(schema, name, after.kind, after.body)}, nil
}

// execOne runs stmt over the extended protocol, which refuses more than one
// statement: text a person typed can only ever be the one statement.
func execOne(ctx context.Context, pool *pgxpool.Pool, stmt string) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return pgErr(err)
	}
	defer conn.Release()
	_, err = conn.Conn().PgConn().ExecParams(ctx, stmt, nil, nil, nil, nil).Close()
	return pgErr(err)
}

func functionOID(rc *plugin.RequestContext) (uint32, error) {
	oid, err := strconv.ParseUint(rc.Param("oid"), 10, 32)
	if err != nil || oid == 0 {
		return 0, fmt.Errorf("%w: function oid is invalid", plugin.ErrInvalidInput)
	}
	return uint32(oid), nil
}

func readFunction(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, oid uint32,
) (string, error) {
	var def string
	if err := q.QueryRow(ctx, `SELECT pg_get_functiondef($1::oid)`, oid).Scan(&def); err != nil {
		return "", pgErr(err)
	}
	return def, nil
}

func functionSource(rc *plugin.RequestContext) (any, error) {
	oid, err := functionOID(rc)
	if err != nil {
		return nil, err
	}
	_, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	return readFunction(rc.Ctx, pool, oid)
}

var routineHead = regexp.MustCompile(`(?is)^\s*CREATE\s+OR\s+REPLACE\s+(FUNCTION|PROCEDURE)\s`)

var errNotThisRoutine = fmt.Errorf("%w: the statement changes another function than the one opened (a new name or argument list creates a new function); do that from the SQL console", plugin.ErrInvalidInput)

func replaceFunction(rc *plugin.RequestContext) (any, error) {
	oid, err := functionOID(rc)
	if err != nil {
		return nil, err
	}
	var req sourceSave
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	if !routineHead.MatchString(req.Content) {
		return nil, fmt.Errorf("%w: the definition must be a CREATE OR REPLACE FUNCTION or PROCEDURE statement", plugin.ErrInvalidInput)
	}
	s, pool, err := dbPool(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	current, err := readFunction(rc.Ctx, pool, oid)
	if err != nil {
		return nil, err
	}
	if !req.Force && req.Original != current {
		return nil, errChangedSinceOpened
	}
	saved, err := replaceRoutine(rc.Ctx, pool, oid, strings.TrimSpace(req.Content))
	if err != nil {
		return nil, err
	}
	return sourceSaved{OK: true, Content: saved}, nil
}

// replaceRoutine runs the statement in a transaction and keeps it only when
// the one catalog row it rewrote is the function that was opened.
func replaceRoutine(ctx context.Context, pool *pgxpool.Pool, oid uint32, stmt string) (string, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return "", pgErr(err)
	}
	defer conn.Release()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return "", pgErr(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Conn().PgConn().ExecParams(ctx, stmt, nil, nil, nil, nil).Close(); err != nil {
		return "", pgErr(err)
	}
	var changed []string
	err = tx.QueryRow(ctx, `
SELECT coalesce(array_agg(oid::text), '{}') FROM pg_proc
WHERE xmin::text = (txid_current() % 4294967296)::text`).Scan(&changed)
	if err != nil {
		return "", pgErr(err)
	}
	if !slices.Equal(changed, []string{strconv.FormatUint(uint64(oid), 10)}) {
		return "", errNotThisRoutine
	}
	def, err := readFunction(ctx, tx, oid)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		if errors.Is(err, pgx.ErrTxCommitRollback) {
			return "", fmt.Errorf("%w: the change was rolled back", plugin.ErrConflict)
		}
		return "", pgErr(err)
	}
	return def, nil
}
