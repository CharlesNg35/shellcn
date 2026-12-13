package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/go-playground/validator/v10"
)

// User is the lean identity of the acting user handed to a route handler.
// Authorization is enforced by the core before the handler runs; a handler only
// needs identity for context and per-owner scoping (e.g. snippets).
type User struct {
	ID          string
	Username    string
	DisplayName string
	Roles       []string
}

// AuditResult is the outcome a handler reports for an audited operation that
// happens inside a long-lived route (e.g. one statement over a WebSocket).
type AuditResult string

const (
	AuditAllowed AuditResult = "allowed"
	AuditDenied  AuditResult = "denied"
	AuditError   AuditResult = "error"
)

// Pagination defaults applied when a request omits or over-asks for a limit.
const (
	DefaultPageLimit = 50
	MaxPageLimit     = 1000
)

// SortKey is one ordering directive for a list route.
type SortKey struct {
	Field string `json:"field"`
	Desc  bool   `json:"desc,omitempty"`
}

// PageRequest carries cursor pagination, filtering, and sorting for list routes.
type PageRequest struct {
	Cursor string            `json:"cursor,omitempty"`
	Limit  int               `json:"limit,omitempty"`
	Filter map[string]string `json:"filter,omitempty"`
	Sort   []SortKey         `json:"sort,omitempty"`
	// Where holds the grid's per-column filters (where.<field>=<op>:<value>).
	Where []ColumnFilter `json:"where,omitempty"`
}

// Search returns the table's free-text filter term (the grid's search box),
// trimmed. The "q" key is the contract — read it through here, never by hand.
func (p PageRequest) Search() string {
	return strings.TrimSpace(p.Filter["q"])
}

// Page is one slice of a paginated list.
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor"`
	Total      *int   `json:"total,omitempty"`
}

// AuditHook records a plugin operation that happens inside a long-lived route,
// such as one query submitted over a WebSocket stream.
type AuditHook func(ctx context.Context, result AuditResult, params map[string]string, err error)

// UploadedFile is a multipart file part made available to route handlers. The
// file bytes are opened lazily so the audit/logging path never materializes them.
type UploadedFile struct {
	Field    string
	Filename string
	Size     int64
	Header   textproto.MIMEHeader

	header *multipart.FileHeader
	open   func() (io.ReadCloser, error)
}

// NewUploadedFile wraps a parsed multipart file header for RequestContext.
func NewUploadedFile(field string, header *multipart.FileHeader) UploadedFile {
	return UploadedFile{
		Field:    field,
		Filename: header.Filename,
		Size:     header.Size,
		Header:   header.Header,
		header:   header,
	}
}

// NewStreamedUpload is an upload whose bytes come from open rather than a
// parsed form, such as a file the core copies from another connection. open
// may be called more than once (a retried write); each call starts over.
// size is -1 when unknown.
func NewStreamedUpload(field, filename string, size int64, open func() (io.ReadCloser, error)) UploadedFile {
	return UploadedFile{Field: field, Filename: filename, Size: size, open: open}
}

// Open opens the uploaded file stream. Callers must close it.
func (f UploadedFile) Open() (io.ReadCloser, error) {
	switch {
	case f.open != nil:
		return f.open()
	case f.header != nil:
		return f.header.Open()
	default:
		return nil, fmt.Errorf("%w: upload %q has no file handle", ErrInvalidInput, f.Field)
	}
}

var validate = validator.New(validator.WithRequiredStructEnabled())

// RequestContext gives a handler typed access to the request without ever
// touching http internals. Bind decodes + validates into a struct, so handlers
// never do panic-prone map[string]any assertions.
type RequestContext struct {
	Ctx      context.Context
	User     User
	Session  Session
	Storage  Storage
	audit    AuditHook
	permit   PermissionCheck
	detailMu sync.Mutex
	detail   map[string]string
	// sealed is set once the gateway has read the detail, after the handler
	// returned; a later AuditDetail has no event left to join.
	sealed bool

	params map[string]string
	query  url.Values
	body   []byte
	form   url.Values
	files  map[string][]UploadedFile
	// formInput is the decoded form once hidden fields are stripped; a nested
	// value travels as JSON text in form, so stripping it there is not possible.
	formInput map[string]any

	proxyPrefix string
}

// PermissionCheck reports whether the request's user may perform permission at
// risk on the request's connection, applying the same policy as a route.
type PermissionCheck func(ctx context.Context, permission string, risk RiskLevel) error

// WithPermissionCheck attaches the core's policy check for Require.
func (rc *RequestContext) WithPermissionCheck(check PermissionCheck) *RequestContext {
	rc.permit = check
	return rc
}

// Require checks a permission beyond the route's own, for a handler that
// performs several kinds of operation in one request (an import that adds,
// renames and deletes). It fails closed: without the core's check attached it
// refuses. The core checks at no less than the route's own risk. The error
// wraps ErrForbidden.
func (rc *RequestContext) Require(permission string, risk RiskLevel) error {
	if rc.permit == nil {
		return fmt.Errorf("%w: %s is not available here", ErrForbidden, permission)
	}
	if err := rc.permit(rc.Ctx, permission, risk); err != nil {
		if errors.Is(err, ErrForbidden) {
			return err
		}
		return fmt.Errorf("%w: %v", ErrForbidden, err) //nolint:errorlint // a failed permission check is forbidden, never the cause's status
	}
	return nil
}

// WithStorage attaches the platform storage surface to a request context.
func (rc *RequestContext) WithStorage(storage Storage) *RequestContext {
	rc.Storage = storage
	return rc
}

// WithProxyPrefix attaches the connection's public proxy mount (core-set).
func (rc *RequestContext) WithProxyPrefix(prefix string) *RequestContext {
	rc.proxyPrefix = strings.TrimSuffix(prefix, "/")
	return rc
}

// ProxyPrefix returns the core-supplied proxy mount, without a trailing slash.
func (rc *RequestContext) ProxyPrefix() string { return rc.proxyPrefix }

// ProxyURL builds the "open in browser" URL: the core-supplied proxy mount
// plus path-escaped segments and a trailing slash.
func (rc *RequestContext) ProxyURL(sub ...string) string {
	var b strings.Builder
	b.WriteString(rc.proxyPrefix)
	for _, s := range sub {
		b.WriteByte('/')
		b.WriteString(url.PathEscape(s))
	}
	b.WriteByte('/')
	return b.String()
}

// WithAuditHook attaches the core audit writer for stream-internal operations.
func (rc *RequestContext) WithAuditHook(hook AuditHook) *RequestContext {
	rc.audit = hook
	return rc
}

// Audit records one operation inside this route. It is a no-op when no core
// audit hook is attached, which keeps plugin unit tests lightweight.
func (rc *RequestContext) Audit(result AuditResult, params map[string]string, err error) {
	if rc.audit != nil {
		rc.audit(rc.Ctx, result, params, err)
	}
}

// AuditDetail adds what the request body asked for to this route's own audit
// event, which otherwise records only the path parameters. The core merges
// the detail into that one event; a path parameter keeps its value when both
// name the same key. External plugins carry it back on the route response.
// It is safe to call from several goroutines of one handler.
//
// Details must never contain secrets (passwords, tokens, keys, file
// contents): the audit log is readable by auditors and is not redacted
// beyond the route's declared secret fields.
//
// A key is at most AuditDetailMaxKey characters of [A-Za-z0-9._-]; any other
// key is dropped, and so is a key the core's own audit fields use (see
// IsReservedAuditKey), so a plugin cannot pose as the path, connection or
// actor. A value loses control and format characters (so it cannot forge
// lines or reorder text in a log viewer) and is cut to AuditDetailMaxValue
// runes. At most AuditDetailMaxKeys keys are kept; later new keys are
// dropped.
//
// Call it before the handler returns. The audit event is written from what
// was recorded by then, so a call made afterwards, such as from a goroutine
// the handler left running, is dropped and logged at debug level.
func (rc *RequestContext) AuditDetail(key, value string) {
	value, ok := CleanAuditDetail(key, value)
	if !ok {
		return
	}
	rc.detailMu.Lock()
	defer rc.detailMu.Unlock()
	if rc.sealed {
		slog.Debug("audit detail dropped: recorded after the handler returned", "key", key)
		return
	}
	if _, exists := rc.detail[key]; !exists && len(rc.detail) >= AuditDetailMaxKeys {
		return
	}
	if rc.detail == nil {
		rc.detail = map[string]string{}
	}
	rc.detail[key] = value
}

// AuditDetails returns a copy of the detail added with AuditDetail. The
// gateway calls it once the handler has returned, and from then on
// AuditDetail drops what it is given.
func (rc *RequestContext) AuditDetails() map[string]string {
	rc.detailMu.Lock()
	defer rc.detailMu.Unlock()
	rc.sealed = true
	if len(rc.detail) == 0 {
		return nil
	}
	out := make(map[string]string, len(rc.detail))
	for k, v := range rc.detail {
		out[k] = v
	}
	return out
}

// NewRequestContext builds a context for the server adapter and for tests.
func NewRequestContext(ctx context.Context, user User, sess Session, params map[string]string, query url.Values, body []byte) *RequestContext {
	return &RequestContext{
		Ctx:     ctx,
		User:    user,
		Session: sess,
		params:  params,
		query:   query,
		body:    body,
	}
}

// NewMultipartRequestContext builds a context for a multipart/form-data request.
func NewMultipartRequestContext(ctx context.Context, user User, sess Session, params map[string]string, query url.Values, form url.Values, files map[string][]UploadedFile) *RequestContext {
	return &RequestContext{
		Ctx:     ctx,
		User:    user,
		Session: sess,
		params:  params,
		query:   query,
		form:    form,
		files:   files,
	}
}

// Param returns a resolved renderer-supplied parameter. Route handlers use it
// for required path placeholders and optional scoped context values.
func (rc *RequestContext) Param(name string) string {
	if rc.params == nil {
		return ""
	}
	return rc.params[name]
}

// ParamOrQuery reads a route value from the path param name or, when the
// route template does not declare it, the "p.<name>" query value generic
// panels send. The value is kept verbatim: an object name may begin or end
// with a space, and a trimmed name would act on a different object. Trim at
// the call site for free text.
func (rc *RequestContext) ParamOrQuery(name string) string {
	if v := rc.Param(name); v != "" {
		return v
	}
	return rc.Query().Get("p." + name)
}

// ParamList splits a param that carries several values joined by sep — e.g. a
// multiselect scope filter, read with sep = ScopeSeparator — dropping blanks. It
// returns nil when the param is absent, so a handler treats "no scope" as "all".
func (rc *RequestContext) ParamList(name, sep string) []string {
	raw := rc.Param(name)
	if raw == "" {
		return nil
	}
	out := make([]string, 0, strings.Count(raw, sep)+1)
	for _, p := range strings.Split(raw, sep) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Query returns the raw query values (list controls + p.* params).
func (rc *RequestContext) Query() url.Values {
	if rc.query == nil {
		return url.Values{}
	}
	return rc.query
}

// Params returns a copy of all resolved parameters.
func (rc *RequestContext) Params() map[string]string {
	out := make(map[string]string, len(rc.params))
	for k, v := range rc.params {
		out[k] = v
	}
	return out
}

// Body returns the raw request body.
func (rc *RequestContext) Body() []byte { return rc.body }

// Uploads returns multipart files for a form field. The returned slice is a copy
// so callers cannot mutate the request context.
func (rc *RequestContext) Uploads(field string) []UploadedFile {
	if rc.files == nil {
		return nil
	}
	files := rc.files[field]
	out := make([]UploadedFile, len(files))
	copy(out, files)
	return out
}

// UploadFields returns the names of multipart fields that carried files.
func (rc *RequestContext) UploadFields() []string {
	if rc.files == nil {
		return nil
	}
	fields := make([]string, 0, len(rc.files))
	for field := range rc.files {
		fields = append(fields, field)
	}
	return fields
}

// Bind decodes the request body into dst and runs struct-tag validation. JSON is
// the default; multipart form values are coerced into JSON-compatible values and
// uploaded bytes remain available through Uploads.
func (rc *RequestContext) Bind(dst any) error {
	body := rc.body
	if rc.form != nil {
		var err error
		body, err = json.Marshal(rc.formMap())
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidInput, err)
		}
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, dst); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidInput, err)
		}
	}
	if err := validate.Struct(dst); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	return nil
}

// ValidateSchema applies the manifest-declared input schema at the core wrapper
// before the handler runs, then strips the values of fields the input hides, so
// Bind, Body and Uploads only carry fields the form would show. Handlers still
// call Bind for typed decoding.
func (rc *RequestContext) ValidateSchema(schema *Schema) error {
	if schema == nil {
		return nil
	}
	values, err := rc.inputValues()
	if err != nil {
		return err
	}
	uploaded := make(map[string]bool, len(rc.files))
	for field := range rc.files {
		uploaded[field] = true
	}
	if err := schema.ValidateValues(values, uploaded); err != nil {
		return err
	}
	return rc.stripHiddenInput(schema)
}

func (s Schema) VisibleValues(values map[string]any, context map[string]any) map[string]any {
	conditionValues := mergedConditionValues(values, context)
	out := map[string]any{}
	for _, group := range s.Groups {
		for _, field := range group.Fields {
			if !visible(field.VisibleWhen, conditionValues) {
				continue
			}
			if value, ok := values[field.Key]; ok {
				out[field.Key] = value
			}
		}
	}
	return out
}

func (s Schema) VisibleSecretKeys(values map[string]any, context map[string]any) []string {
	conditionValues := mergedConditionValues(values, context)
	var keys []string
	for _, group := range s.Groups {
		for _, field := range group.Fields {
			if field.Secret && visible(field.VisibleWhen, conditionValues) {
				keys = append(keys, field.Key)
			}
		}
	}
	return keys
}

func mergedConditionValues(values map[string]any, context map[string]any) map[string]any {
	if len(context) == 0 {
		return values
	}
	out := make(map[string]any, len(values)+len(context))
	for key, value := range values {
		out[key] = value
	}
	for key, value := range context {
		out[key] = value
	}
	return out
}

func (rc *RequestContext) inputValues() (map[string]any, error) {
	if rc.form != nil {
		return rc.formMap(), nil
	}
	if len(rc.body) == 0 {
		return map[string]any{}, nil
	}
	var values map[string]any
	if err := json.Unmarshal(rc.body, &values); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	if values == nil {
		values = map[string]any{}
	}
	return values, nil
}

func (rc *RequestContext) formMap() map[string]any {
	if rc.formInput != nil {
		return rc.formInput
	}
	return formValues(rc.form)
}

func formValues(values url.Values) map[string]any {
	out := make(map[string]any, len(values))
	for key, vals := range values {
		if len(vals) == 1 {
			out[key] = parseFormScalar(vals[0])
			continue
		}
		items := make([]any, 0, len(vals))
		for _, value := range vals {
			items = append(items, parseFormScalar(value))
		}
		out[key] = items
	}
	return out
}

func parseFormScalar(value string) any {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return value
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") ||
		trimmed == "true" || trimmed == "false" || trimmed == "null" ||
		(trimmed[0] >= '0' && trimmed[0] <= '9') || trimmed[0] == '-' {
		var decoded any
		if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
			return decoded
		}
	}
	return value
}

// Page parses cursor/limit/filter/sort from the query and clamps the limit.
func (rc *RequestContext) Page() (PageRequest, error) {
	q := rc.Query()
	p := PageRequest{Cursor: q.Get("cursor"), Limit: DefaultPageLimit}

	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return PageRequest{}, fmt.Errorf("%w: limit must be an integer", ErrInvalidInput)
		}
		p.Limit = n
	}
	if p.Limit <= 0 {
		p.Limit = DefaultPageLimit
	}
	if p.Limit > MaxPageLimit {
		p.Limit = MaxPageLimit
	}

	for key, vals := range q {
		if len(vals) == 0 {
			continue
		}
		switch {
		case key == "filter":
			if p.Filter == nil {
				p.Filter = map[string]string{}
			}
			p.Filter["q"] = vals[0]
		case strings.HasPrefix(key, "filter."):
			if p.Filter == nil {
				p.Filter = map[string]string{}
			}
			p.Filter[strings.TrimPrefix(key, "filter.")] = vals[0]
		}
	}

	sortKeys, err := parseSort(q["sort"])
	if err != nil {
		return PageRequest{}, err
	}
	p.Sort = sortKeys
	where, err := parseWhere(q)
	if err != nil {
		return PageRequest{}, err
	}
	p.Where = where
	return p, nil
}
