package plugin

import (
	"encoding/json"
	"time"
)

// PanelType selects which core renderer component a tab/detail panel uses.
type PanelType string

const (
	PanelTerminal      PanelType = "terminal"
	PanelFileBrowser   PanelType = "file_browser"
	PanelTable         PanelType = "table"
	PanelMetrics       PanelType = "metrics"
	PanelLogStream     PanelType = "log_stream"
	PanelCodeEditor    PanelType = "code_editor"
	PanelDiff          PanelType = "diff"
	PanelDocument      PanelType = "document"
	PanelQueryEditor   PanelType = "query_editor"
	PanelRemoteDesktop PanelType = "remote_desktop"
	PanelForm          PanelType = "form"
	PanelEnroll        PanelType = "enroll"
	PanelDashboard     PanelType = "dashboard"
	PanelObjectDetail  PanelType = "object_detail"
	PanelTimeline      PanelType = "timeline"
	PanelTaskProgress  PanelType = "task_progress"
	PanelSplit         PanelType = "split"
	PanelCanvas        PanelType = "canvas"
	PanelWasm          PanelType = "wasm"
	PanelWebProxy      PanelType = "web_proxy"

	PanelGraph      PanelType = "graph"
	PanelTrace      PanelType = "trace"
	PanelKV         PanelType = "kv"
	PanelHTTPClient PanelType = "http_client"
)

// PanelTheme is the core light/dark hint sent to drawable stream panels. It is
// advisory: plugins should use it only for colors, never for behavior or auth.
type PanelTheme string

const (
	PanelThemeLight PanelTheme = "light"
	PanelThemeDark  PanelTheme = "dark"
)

// PanelConfig is closed to this package so config fields cannot accept arbitrary
// data.
type PanelConfig interface{ panelConfig() }

func (TableConfig) panelConfig()         {}
func (FileBrowserConfig) panelConfig()   {}
func (FormPanelConfig) panelConfig()     {}
func (DashboardConfig) panelConfig()     {}
func (MetricsConfig) panelConfig()       {}
func (GraphConfig) panelConfig()         {}
func (TraceConfig) panelConfig()         {}
func (KVConfig) panelConfig()            {}
func (TerminalConfig) panelConfig()      {}
func (CodeEditorConfig) panelConfig()    {}
func (DiffConfig) panelConfig()          {}
func (DocumentConfig) panelConfig()      {}
func (QueryEditorConfig) panelConfig()   {}
func (HTTPClientConfig) panelConfig()    {}
func (RemoteDesktopConfig) panelConfig() {}
func (ObjectDetailConfig) panelConfig()  {}
func (TimelineConfig) panelConfig()      {}
func (TaskProgressConfig) panelConfig()  {}
func (SplitConfig) panelConfig()         {}
func (CanvasConfig) panelConfig()        {}
func (WasmConfig) panelConfig()          {}
func (WebProxyConfig) panelConfig()      {}
func (LogStreamConfig) panelConfig()     {}

// StreamKind tags the long-lived channel a panel binds to.
type StreamKind string

const (
	// StreamTerminal output is held to what the browser has rendered, credited
	// by acks it sends in-band, so a terminal stream reads its client
	// continuously (TerminalBridge does); output waits briefly whenever no read
	// is outstanding.
	StreamTerminal StreamKind = "terminal"
	// StreamLogs carries newline-terminated lines, written with WriteLogLine
	// so the viewer finds each line's source and timestamp. The core guards the
	// stream (GuardLogStream): only WriteLogNotice can emit a notice line and
	// only WriteLogCursor a resume cursor.
	StreamLogs    StreamKind = "logs"
	StreamQuery   StreamKind = "query"
	StreamDesktop StreamKind = "desktop"
	StreamMetrics StreamKind = "metrics"
	StreamTask    StreamKind = "task"
	StreamCanvas  StreamKind = "canvas"
	// StreamResource is a server-push watch of resource state: list deltas for a
	// table/tree or object snapshots for a detail/editor.
	StreamResource StreamKind = "resource"
)

// DataSource binds a panel to a route by id; params interpolate from the active
// resource or static values. The core resolves RouteID + params to a URL.
type DataSource struct {
	RouteID string            `json:"routeId"`
	Method  Method            `json:"method,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
	// Synced marks a watch route that sends a ResourceEventSynced frame once
	// its stream is live; the client relists on that frame (first open and
	// every reopen) rather than when the socket opens.
	Synced bool `json:"synced,omitempty"`
}

// ColumnType selects a cell renderer for a table column.
type ColumnType string

const (
	ColumnText         ColumnType = "text"
	ColumnBadge        ColumnType = "badge"
	ColumnBytes        ColumnType = "bytes"
	ColumnDateTime     ColumnType = "datetime"
	ColumnRelativeTime ColumnType = "relative_time"
	ColumnDuration     ColumnType = "duration"
	ColumnNumber       ColumnType = "number"
	ColumnPercent      ColumnType = "percent"
	ColumnBool         ColumnType = "bool"
	ColumnJSON         ColumnType = "json"
	ColumnIcon         ColumnType = "icon"
	// ColumnList shows a list of names (roles, policies, subjects) as chips;
	// a string reads as one item.
	ColumnList ColumnType = "list"
)

// ColumnEditor selects the input used when a table column is explicitly editable.
type ColumnEditor string

const (
	ColumnEditorText     ColumnEditor = "text"
	ColumnEditorTextarea ColumnEditor = "textarea"
	ColumnEditorNumber   ColumnEditor = "number"
	ColumnEditorToggle   ColumnEditor = "toggle"
	ColumnEditorSelect   ColumnEditor = "select"
	ColumnEditorJSON     ColumnEditor = "json"
)

type Column struct {
	Key      string     `json:"key"`
	Label    string     `json:"label"`
	Sortable bool       `json:"sortable,omitempty"`
	Type     ColumnType `json:"type,omitempty"`
	Width    string     `json:"width,omitempty"`
	// Editable opts this column into table cell editing. Editor declares the
	// concrete input; table-level Editable only enables mutation routes.
	Editable bool         `json:"editable,omitempty"`
	Editor   ColumnEditor `json:"editor,omitempty"`
	Options  []Option     `json:"options,omitempty"`
	// ReadOnly marks display-only values. Nullable lets editors clear a cell to
	// empty/null.
	ReadOnly bool `json:"readOnly,omitempty"`
	Nullable bool `json:"nullable,omitempty"`
	// Precision fixes fraction digits for number/percent cells.
	Precision *int `json:"precision,omitempty"`
	// Severities maps lower-cased badge values to colors.
	Severities map[string]Severity `json:"severities,omitempty"`
	// Filterable offers a per-column filter; the list route must honor
	// PageRequest.Where for this key. FilterOps narrows the offered operators
	// (empty → a default set for the column type).
	Filterable bool       `json:"filterable,omitempty"`
	FilterOps  []FilterOp `json:"filterOps,omitempty"`
	// DataType is the backend's own type name, shown in the header. PrimaryKey
	// and ForeignKey mark key columns (ForeignKey names the referenced object).
	DataType   string `json:"dataType,omitempty"`
	PrimaryKey bool   `json:"primaryKey,omitempty"`
	ForeignKey string `json:"foreignKey,omitempty"`
	// Redacted marks a column whose values the backend masks; copies emit no
	// value for it.
	Redacted bool `json:"redacted,omitempty"`
	// Reveal names a RevealsSecret route returning {"value": ...} for one
	// row, so a redacted cell offers a Reveal button that shows the value
	// through an audited call. RevealParams are its params, interpolated
	// against the row ("${record.name}").
	Reveal       string            `json:"reveal,omitempty"`
	RevealParams map[string]string `json:"revealParams,omitempty"`

	// MinWidth and MaxWidth ("6rem", "240px") bound the width the grid picks
	// from the content; Width stays the preferred width.
	MinWidth string `json:"minWidth,omitempty"`
	MaxWidth string `json:"maxWidth,omitempty"`
	// Priority orders which columns give up width when the panel is narrow.
	Priority ColumnPriority `json:"priority,omitempty"`
	// Truncate picks where a value too long for its cell is cut; the full
	// value is always offered on hover.
	Truncate TruncateMode `json:"truncate,omitempty"`
	// TextKey shows another row field as a badge's text while Key still picks
	// its colour, e.g. a state-coloured badge reading "Up 2 minutes".
	TextKey string `json:"textKey,omitempty"`
}

// ColumnPriority orders which columns give up width: low ones shrink first,
// high ones keep their content width, empty is normal.
type ColumnPriority string

const (
	ColumnPriorityHigh ColumnPriority = "high"
	ColumnPriorityLow  ColumnPriority = "low"
)

// TruncateMode picks where a long value is cut: end (the default) cuts the
// tail; middle keeps the head and tail, for hashes, image references, paths
// and generated names.
type TruncateMode string

const (
	TruncateEnd    TruncateMode = "end"
	TruncateMiddle TruncateMode = "middle"
)

// SQLQuote selects how SQLCopy quotes identifiers.
type SQLQuote string

const (
	SQLQuoteDouble   SQLQuote = "double"   // "name" (ANSI, PostgreSQL)
	SQLQuoteBacktick SQLQuote = "backtick" // `name` (MySQL)
)

// SQLCopy names the table an INSERT copy targets. Table holds the qualified
// name's parts, templated like route params (e.g. "${resource.name}").
type SQLCopy struct {
	Quote SQLQuote `json:"quote"`
	Table []string `json:"table"`
}

// RowClickAction declares what a click on a table row's body does.
type RowClickAction string

const (
	RowClickNavigate RowClickAction = "navigate" // open the row's ref resource
	RowClickDetail   RowClickAction = "detail"   // open the per-row details dialog
	RowClickSelect   RowClickAction = "select"   // toggle row selection
	RowClickNone     RowClickAction = "none"
)

// MaxInlineActions bounds TableConfig.InlineActionIDs, so every row keeps
// room for its data.
const MaxInlineActions = 2

// TableConfig drives the generic table panel. Editable tables use RowKey plus
// Insert/Update/Delete routes with uniform mutation bodies.
type TableConfig struct {
	Columns       []Column    `json:"columns,omitempty"`
	ColumnsSource *DataSource `json:"columnsSource,omitempty"`
	Watch         *DataSource `json:"watch,omitempty"`
	ActionIDs     []string    `json:"actionIds,omitempty"`
	RowActionIDs  []string    `json:"rowActionIds,omitempty"`
	// MenuActionIDs are single-row actions offered in each row's ⋮ and
	// right-click menu (with the row as the action's resource), next to the
	// RowActionIDs.
	MenuActionIDs []string `json:"menuActionIds,omitempty"`
	// InlineActionIDs are a row's main actions (Open, Connect), shown as a
	// labeled button on every row instead of only in its ⋮ menu, where they
	// stay too. At most MaxInlineActions.
	InlineActionIDs []string `json:"inlineActionIds,omitempty"`
	// Selectable makes rows selectable (checkboxes) even without RowActionIDs —
	// for a browse table where actions live in the detail view, not a row bar.
	// Declaring RowActionIDs implies it.
	Selectable bool `json:"selectable,omitempty"`

	// RefreshIntervalMs re-fetches the current page on a cadence and replaces it
	// in place — preferred over Watch for high-churn tables where per-row diffs
	// would flood the client.
	RefreshIntervalMs int `json:"refreshIntervalMs,omitempty"`
	// Controls are filters shown above the rows ("Active only", "Hide
	// sleeping"); each value is merged into the source params and the page
	// reloads. A refreshing table also lets the user pause or change the
	// cadence; RefreshIntervalMs is its default.
	Controls []TableControl `json:"controls,omitempty"`
	// DefaultSort is the column the table sorts by on first load.
	DefaultSort *SortKey `json:"defaultSort,omitempty"`
	// Tree shows the rows as an expandable hierarchy (see TableTree).
	Tree *TableTree `json:"tree,omitempty"`

	Editable  bool        `json:"editable,omitempty"`
	RowKey    []string    `json:"rowKey,omitempty"`
	Insert    *DataSource `json:"insert,omitempty"`
	Update    *DataSource `json:"update,omitempty"`
	Delete    *DataSource `json:"delete,omitempty"`
	EmptyText string      `json:"emptyText,omitempty"`
	// Note is a short, quiet line shown above the rows (what the table hides,
	// what an action records).
	Note string `json:"note,omitempty"`

	// StagedEdits batches local row edits until the user commits or discards them.
	StagedEdits bool `json:"stagedEdits,omitempty"`

	// SQLCopy lets the grid copy rows as INSERT statements.
	SQLCopy *SQLCopy `json:"sqlCopy,omitempty"`

	// HiddenColumns omits helper fields when columns are inferred from row data.
	HiddenColumns []string `json:"hiddenColumns,omitempty"`

	// Exportable opts the table into the generic CSV/JSON export of loaded rows.
	// Off by default so a plugin must deliberately allow data to leave the grid.
	Exportable bool `json:"exportable,omitempty"`

	// RowClick overrides the automatic row-body click (navigate a navigable row,
	// else select); empty uses that default.
	RowClick RowClickAction `json:"rowClick,omitempty"`

	// Compact renders a card-style table: no filter, column, density, refresh
	// or export controls and no pager while every row fits one page. Sorting,
	// row menus and declared actions stay. Tables inside dashboard cards and
	// dialogs are compact on their own when their rows fit one page.
	Compact bool `json:"compact,omitempty"`
}

// TableTree shows a table's rows as a hierarchy. The first fetch returns the
// roots; a row's children come lazily from the same source with ParentParam set
// to the row's IDKey value, each level paging with its own cursor. While the
// search box or a column filter is active the grid shows the matches flat, and
// the route should return them flat (TreeRows does). WhenParam makes the tree
// optional: it applies only while that param (usually a TableControl toggle) is
// set.
type TableTree struct {
	IDKey          string `json:"idKey"`
	HasChildrenKey string `json:"hasChildrenKey,omitempty"`
	ParentParam    string `json:"parentParam,omitempty"`
	WhenParam      string `json:"whenParam,omitempty"`
}

// DefaultTreeParentParam is the param a TableTree child fetch sets when the
// tree declares no ParentParam.
const DefaultTreeParentParam = "parent"

// Parent returns the param the child fetch sets.
func (t TableTree) Parent() string {
	if t.ParentParam == "" {
		return DefaultTreeParentParam
	}
	return t.ParentParam
}

// MarshalJSON always names the parent param, so the default lives only here.
func (t TableTree) MarshalJSON() ([]byte, error) {
	type plain TableTree
	p := plain(t)
	p.ParentParam = t.Parent()
	return json.Marshal(p)
}

// TableControlType is the kind of control a table offers above its rows.
type TableControlType string

const (
	TableControlToggle TableControlType = "toggle"
	TableControlSelect TableControlType = "select"
)

// TableControl re-parameterizes a table's source. A toggle sends Param=On
// while it is on and omits Param while off; a select sends the chosen option's
// value, and an empty value omits Param. Default is the starting value (On to
// start a toggle switched on). The user's choice is remembered per table.
type TableControl struct {
	Param   string           `json:"param"`
	Label   string           `json:"label"`
	Type    TableControlType `json:"type,omitempty"`
	On      string           `json:"on,omitempty"`
	Default string           `json:"default,omitempty"`
	Options []FilterOption   `json:"options,omitempty"`
}

// FileBrowserConfig wires the generic file browser to plugin routes.
type FileBrowserConfig struct {
	PathParam string            `json:"pathParam,omitempty"`
	Routes    FileBrowserRoutes `json:"routes,omitempty"`
	Upload    FileUploadConfig  `json:"upload,omitempty"`
	Writable  bool              `json:"writable,omitempty"`
	// Controls re-parameterize every file operation: the chosen value is merged
	// into the route params and the listing reloads.
	Controls []StreamControl `json:"controls,omitempty"`
}

// FileBrowserRoutes groups request/response file operations.
type FileBrowserRoutes struct {
	Read     string `json:"read,omitempty"`
	Download string `json:"download,omitempty"`
	Write    string `json:"write,omitempty"`
	Mkdir    string `json:"mkdir,omitempty"`
	Rename   string `json:"rename,omitempty"`
	Delete   string `json:"delete,omitempty"`
	Move     string `json:"move,omitempty"`
	Copy     string `json:"copy,omitempty"`
	Chmod    string `json:"chmod,omitempty"`
	// Chown changes owner and group from {paths, owner, group}; owner and
	// group take a name or a numeric id, and an empty one is left as is.
	Chown   string `json:"chown,omitempty"`
	Archive string `json:"archive,omitempty"`
	// Search finds entries by name below the folder in the path param, from
	// the "q" param. It answers {items, truncated, reason, scanned} and bounds
	// its own walk (depth, results, time).
	Search string `json:"search,omitempty"`
	// Details answers protocol facts for the path param as titled sections
	// of label/value rows ({sections: [{title, rows: [{label, value, mono}]}]}),
	// shown under an entry's properties.
	Details string `json:"details,omitempty"`
	// Link answers a time-limited direct URL for the file in the path param
	// ({url, expiresIn}), from the "expiry" param in seconds.
	Link string `json:"link,omitempty"`
}

// MaxUploadBytes is the gateway's per-request upload cap. A file browser's
// upload.maxBytes may lower it but never exceed it; the browser enforces it
// before sending anything.
const MaxUploadBytes int64 = 128 << 20

// FileUploadConfig configures browser-to-backend uploads for a file browser.
// Its route should answer an UploadResult, so a caller learns the stored
// names without listing the folder.
type FileUploadConfig struct {
	RouteID   string `json:"routeId,omitempty"`
	FieldName string `json:"fieldName,omitempty"`
	Multiple  bool   `json:"multiple,omitempty"`
	MaxBytes  int64  `json:"maxBytes,omitempty"`
	// KeepBoth says the route accepts keep_both=1: a file whose name is taken
	// is written under the first free "name (n).ext" in one upload, and the
	// answer's UploadResult names it. Empty means unsupported.
	KeepBoth KeepBothMode `json:"keepBoth,omitempty"`
}

// KeepBothMode is how firmly an upload route reserves a kept copy's name.
type KeepBothMode string

const (
	// KeepBothExclusive creates the copy with an exclusive create, so two
	// uploads can never land on the same name.
	KeepBothExclusive KeepBothMode = "exclusive"
	// KeepBothChecked re-checks the name right before the write; two uploads
	// racing for the same name can still overwrite one another.
	KeepBothChecked KeepBothMode = "checked"
)

type FormPanelConfig struct {
	SubmitRouteID string            `json:"submitRouteId,omitempty"`
	SubmitMethod  Method            `json:"submitMethod,omitempty"`
	SubmitLabel   string            `json:"submitLabel,omitempty"`
	Params        map[string]string `json:"params,omitempty"`
	SaveToast     *SaveToast        `json:"saveToast,omitempty"`
	SaveDismiss   SaveDismiss       `json:"saveDismiss,omitempty"`
}

// DashboardConfig renders multiple panels in one responsive grid.
type DashboardConfig struct {
	Cells []Panel `json:"cells,omitempty"`
}

type ObjectDetailField struct {
	Key   string     `json:"key"`
	Label string     `json:"label,omitempty"`
	Type  ColumnType `json:"type,omitempty"`
	Usage *UsageSpec `json:"usage,omitempty"`
	// Copy is accepted for compatibility; every plain value is copyable.
	Copy bool `json:"copy,omitempty"`
	// Unit is appended to a number value ("ops/s"). Precision fixes the
	// fraction digits of number and percent values; nil lets the renderer pick.
	Unit      string `json:"unit,omitempty"`
	Precision *int   `json:"precision,omitempty"`
	// EmptyText replaces the dash shown when the value is missing ("None running").
	EmptyText string `json:"emptyText,omitempty"`
	// Redacted fields are masked by the core: the panel's source route must list
	// the key in Route.Redact. Reveal optionally names a GET route returning
	// {"value": ...} so the user can show the value through an audited call.
	Redacted   bool                `json:"redacted,omitempty"`
	Reveal     string              `json:"reveal,omitempty"`
	Severities map[string]Severity `json:"severities,omitempty"`
}

type UsageSpec struct {
	PercentKey string     `json:"percentKey,omitempty"`
	UsedKey    string     `json:"usedKey,omitempty"`
	TotalKey   string     `json:"totalKey,omitempty"`
	UsedType   ColumnType `json:"usedType,omitempty"`
	TotalType  ColumnType `json:"totalType,omitempty"`
	Unit       string     `json:"unit,omitempty"`
	TotalLabel string     `json:"totalLabel,omitempty"`
	WarnAt     *float64   `json:"warnAt,omitempty"`
	CriticalAt *float64   `json:"criticalAt,omitempty"`
	// LowerIsWorse flips the thresholds: at or below WarnAt warns, at or
	// below CriticalAt is critical (free space, hit ratio, battery).
	LowerIsWorse bool `json:"lowerIsWorse,omitempty"`
}

// SectionLayout selects how an object-detail section presents its fields.
type SectionLayout string

const (
	SectionList  SectionLayout = "list"  // label/value rows (default)
	SectionStats SectionLayout = "stats" // KPI tiles; usage fields get a meter
	SectionFacts SectionLayout = "facts" // one flat strip of short facts, no card
)

type ObjectDetailSection struct {
	Title  string              `json:"title,omitempty"`
	Layout SectionLayout       `json:"layout,omitempty"`
	Fields []ObjectDetailField `json:"fields,omitempty"`
}

type ObjectDetailConfig struct {
	Sections  []ObjectDetailSection `json:"sections,omitempty"`
	RawToggle bool                  `json:"rawToggle,omitempty"`
	// Watch is an optional StreamResource source that live-updates the panel.
	Watch *DataSource `json:"watch,omitempty"`
}

// MetricUsage renders one live used/capacity row in a metrics panel. It uses
// the same field contract as object-detail usage rows so static and streaming
// capacity displays stay consistent.
type MetricUsage = ObjectDetailField

type TimelineConfig struct {
	TimestampField    string `json:"timestampField,omitempty"`
	TitleField        string `json:"titleField,omitempty"`
	BodyField         string `json:"bodyField,omitempty"`
	SeverityField     string `json:"severityField,omitempty"`
	IconField         string `json:"iconField,omitempty"`
	ResourceField     string `json:"resourceField,omitempty"`
	EmptyText         string `json:"emptyText,omitempty"`
	RefreshIntervalMs int    `json:"refreshIntervalMs,omitempty"`
	// Watch is an optional StreamResource source, preferred over RefreshIntervalMs.
	Watch *DataSource `json:"watch,omitempty"`
}

type TaskProgressConfig struct {
	Title         string `json:"title,omitempty"`
	CancelRouteID string `json:"cancelRouteId,omitempty"`
	RetryRouteID  string `json:"retryRouteId,omitempty"`
}

type SplitOrientation string

const (
	SplitHorizontal SplitOrientation = "horizontal"
	SplitVertical   SplitOrientation = "vertical"
)

type SplitPanel struct {
	Panel
	Size    int `json:"size,omitempty"`
	MinSize int `json:"minSize,omitempty"`
}

type SplitConfig struct {
	Orientation SplitOrientation `json:"orientation,omitempty"`
	Panels      []SplitPanel     `json:"panels,omitempty"`
}

type CanvasWheelMode string

const (
	// CanvasWheelAuto captures wheel events for interactive resize/fit canvases
	// and leaves wheel scrolling to the browser for scroll-mode canvases.
	CanvasWheelAuto CanvasWheelMode = "auto"
	// CanvasWheelCapture sends every wheel event to the plugin. Use it only when
	// wheel gestures are part of the canvas interaction model.
	CanvasWheelCapture CanvasWheelMode = "capture"
	// CanvasWheelModified sends wheel events only with Alt, Ctrl, or Meta held,
	// keeping ordinary panel scrolling available.
	CanvasWheelModified CanvasWheelMode = "modified"
	// CanvasWheelNone disables plugin wheel input.
	CanvasWheelNone CanvasWheelMode = "none"
)

type CanvasScaleMode string

const (
	// CanvasScaleResize makes the browser report the viewport as the logical
	// drawing surface. Use it when the plugin can redraw responsively.
	CanvasScaleResize CanvasScaleMode = "resize"
	// CanvasScaleFit keeps a fixed logical surface and scales it into the panel,
	// while pointer and wheel coordinates remain in logical units.
	CanvasScaleFit CanvasScaleMode = "fit"
	// CanvasScaleScroll keeps a fixed logical surface at 1:1 CSS pixels and lets
	// the panel scroll. Use it for naturally large surfaces.
	CanvasScaleScroll CanvasScaleMode = "scroll"
)

// CanvasConfig declares a plugin-driven 2D canvas surface. The frontend owns the
// DOM and rendering engine; plugins send typed canvas frames and receive typed
// input/resize events.
type CanvasConfig struct {
	Width     int             `json:"width,omitempty"`
	Height    int             `json:"height,omitempty"`
	ScaleMode CanvasScaleMode `json:"scaleMode,omitempty"`
	// MinScale and MaxScale clamp fit-mode display scaling. They do not change
	// logical coordinates.
	MinScale    float64         `json:"minScale,omitempty"`
	MaxScale    float64         `json:"maxScale,omitempty"`
	HiDPI       bool            `json:"hidpi,omitempty"`
	Interactive bool            `json:"interactive,omitempty"`
	Keyboard    bool            `json:"keyboard,omitempty"`
	Pointer     bool            `json:"pointer,omitempty"`
	WheelMode   CanvasWheelMode `json:"wheelMode,omitempty"`
	// ResizeEvents controls whether ready/resize events are sent with logical
	// size, viewport size, scale, DPR, and theme.
	ResizeEvents   bool   `json:"resizeEvents,omitempty"`
	Background     string `json:"background,omitempty"`
	FocusOnPointer bool   `json:"focusOnPointer,omitempty"`
	AriaLabel      string `json:"ariaLabel,omitempty"`
	Instructions   string `json:"instructions,omitempty"`
}

type WasmRuntime string

const (
	WasmRuntimeGo      WasmRuntime = "go"
	WasmRuntimeGeneric WasmRuntime = "generic"
)

type WasmScaleMode string

const (
	WasmScaleFit    WasmScaleMode = "fit"
	WasmScaleResize WasmScaleMode = "resize"
	WasmScaleScroll WasmScaleMode = "scroll"
)

type WasmAsset struct {
	Path   string     `json:"path"`
	MIME   string     `json:"mime,omitempty"`
	Source DataSource `json:"source"`
}

type WasmBoot struct {
	Scripts []string `json:"scripts,omitempty"`
}

// WasmCapabilities are the browser features the app's frame may use beyond
// keyboard and pointer input, which it always gets. Audio lets it start sound
// without a click first (the frame's autoplay permission).
type WasmCapabilities struct {
	Audio       bool `json:"audio,omitempty"`
	Fullscreen  bool `json:"fullscreen,omitempty"`
	PointerLock bool `json:"pointerLock,omitempty"`
	Gamepad     bool `json:"gamepad,omitempty"`
}

type WasmBridgeRoute struct {
	RouteID string            `json:"routeId"`
	Method  Method            `json:"method,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
}

type WasmBridgeStream struct {
	RouteID string            `json:"routeId"`
	Params  map[string]string `json:"params,omitempty"`
}

type WasmBridge struct {
	Routes  []WasmBridgeRoute  `json:"routes,omitempty"`
	Streams []WasmBridgeStream `json:"streams,omitempty"`
}

// WasmConfig declares a sandboxed browser-side app. Entry is the primary app
// artifact, usually a WASM binary. For generic JavaScript-owned runtimes, boot
// scripts own startup and may load Entry through the bridge.
// The core owns the iframe, CSP, asset URLs, and bridge.
type WasmConfig struct {
	Entry        string           `json:"entry"`
	Runtime      WasmRuntime      `json:"runtime,omitempty"`
	Boot         WasmBoot         `json:"boot,omitempty"`
	Assets       []WasmAsset      `json:"assets,omitempty"`
	Width        int              `json:"width,omitempty"`
	Height       int              `json:"height,omitempty"`
	ScaleMode    WasmScaleMode    `json:"scaleMode,omitempty"`
	Capabilities WasmCapabilities `json:"capabilities,omitempty"`
	Bridge       WasmBridge       `json:"bridge,omitempty"`
	AriaLabel    string           `json:"ariaLabel,omitempty"`
	Instructions string           `json:"instructions,omitempty"`
}

type WebProxyCapability string

const (
	WebProxyCapabilityClipboard  WebProxyCapability = "clipboard"
	WebProxyCapabilityDownloads  WebProxyCapability = "downloads"
	WebProxyCapabilityFullscreen WebProxyCapability = "fullscreen"
	WebProxyCapabilityPopups     WebProxyCapability = "popups"
)

// WebProxyConfig embeds the connection-scoped HTTP proxy as a panel.
type WebProxyConfig struct {
	Path          string               `json:"path,omitempty"`
	Capabilities  []WebProxyCapability `json:"capabilities,omitempty"`
	OpenExternal  bool                 `json:"openExternal,omitempty"`
	InlineToolbar *bool                `json:"inlineToolbar,omitempty"`
	AriaLabel     string               `json:"ariaLabel,omitempty"`
	Instructions  string               `json:"instructions,omitempty"`
}

// MetricStat is one KPI number card in the metrics panel.
type MetricStat struct {
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
	Unit  string `json:"unit,omitempty"`
}

// MetricGauge is one radial/doughnut gauge (current value vs Max; Max 0 = 100,
// i.e. a percentage).
type MetricGauge struct {
	Key        string   `json:"key"`
	Label      string   `json:"label,omitempty"`
	Unit       string   `json:"unit,omitempty"`
	Max        float64  `json:"max,omitempty"`
	WarnAt     *float64 `json:"warnAt,omitempty"`
	CriticalAt *float64 `json:"criticalAt,omitempty"`
	// LowerIsWorse makes a value at or below the thresholds the bad one.
	LowerIsWorse bool `json:"lowerIsWorse,omitempty"`
}

// MetricSeries is one line in the metrics history. Series sharing a Group
// share one chart (series without one are grouped by unit); WarnAt and
// CriticalAt draw threshold lines in the series' own unit; nil is unset, and
// 0 is a threshold like any other.
type MetricSeries struct {
	Key        string   `json:"key"`
	Label      string   `json:"label,omitempty"`
	Unit       string   `json:"unit,omitempty"`
	Group      string   `json:"group,omitempty"`
	WarnAt     *float64 `json:"warnAt,omitempty"`
	CriticalAt *float64 `json:"criticalAt,omitempty"`
	// LowerIsWorse makes a value at or below the thresholds the bad one.
	LowerIsWorse bool `json:"lowerIsWorse,omitempty"`
	// ThresholdOf makes WarnAt and CriticalAt percentages of this sample field
	// (a memory limit, a quota) instead of values in the series' unit; a sample
	// without the field draws no threshold lines.
	ThresholdOf string `json:"thresholdOf,omitempty"`
}

// MetricsConfig selects the stat, usage, gauge, and series keys rendered from
// metric stream frames. Prefer Usage for values that have used/total context.
type MetricsConfig struct {
	Stats  []MetricStat   `json:"stats,omitempty"`
	Gauges []MetricGauge  `json:"gauges,omitempty"`
	Usage  []MetricUsage  `json:"usage,omitempty"`
	Series []MetricSeries `json:"series,omitempty"`
}

// GraphLayout picks the initial arrangement. Grid lays out each connected
// component on its own and packs the components (and unlinked nodes) into rows;
// LR and TB run one layered layout in that direction; Manual starts from Grid and
// remembers the positions the user drags nodes to.
type GraphLayout string

const (
	GraphLayoutGrid   GraphLayout = "grid"
	GraphLayoutLR     GraphLayout = "lr"
	GraphLayoutTB     GraphLayout = "tb"
	GraphLayoutManual GraphLayout = "manual"
)

type GraphConfig struct {
	Layout  GraphLayout `json:"layout,omitempty"`
	FitView bool        `json:"fitView,omitempty"`
	// ExpandRouteID makes nodes expandable through a read route.
	ExpandRouteID string `json:"expandRouteId,omitempty"`
	ExpandParam   string `json:"expandParam,omitempty"`
	// Exportable controls client-side graph image export. Nil means enabled.
	Exportable *bool `json:"exportable,omitempty"`
}

type TraceConfig struct {
	ServiceField string `json:"serviceField,omitempty"`
}

type KVConfig struct {
	CreateRouteID string `json:"createRouteId,omitempty"`
	ReadRouteID   string `json:"readRouteId,omitempty"`
	WriteRouteID  string `json:"writeRouteId,omitempty"`
	DeleteRouteID string `json:"deleteRouteId,omitempty"`
	KeyParam      string `json:"keyParam,omitempty"`
	Writable      bool   `json:"writable,omitempty"`
	// ValueTypes enables a type picker; empty means plain value editing.
	ValueTypes []string `json:"valueTypes,omitempty"`
	// Delimiter groups keys into a namespace tree (e.g. ":"); empty offers only
	// the flat list.
	Delimiter string `json:"delimiter,omitempty"`
	// Member routes page through a collection value and change one member at a
	// time, so values too large to edit whole stay editable.
	MembersRouteID      string `json:"membersRouteId,omitempty"`
	MemberWriteRouteID  string `json:"memberWriteRouteId,omitempty"`
	MemberDeleteRouteID string `json:"memberDeleteRouteId,omitempty"`
	// ExpireRouteID sets or clears a key's expiry from {"ttl": seconds}; a ttl
	// of 0 or less removes it. RenameRouteID and CopyRouteID take {"to": key}
	// and refuse to replace an existing key.
	ExpireRouteID string `json:"expireRouteId,omitempty"`
	RenameRouteID string `json:"renameRouteId,omitempty"`
	CopyRouteID   string `json:"copyRouteId,omitempty"`
	// OriginalKey makes saves send the value the editor loaded under this body
	// key, so the write route can refuse (409) to replace a concurrent change.
	// A body with "force": true skips the check.
	OriginalKey string `json:"originalKey,omitempty"`
}

// TerminalConfig opts a terminal panel into extra controls. Off by default so a
// plugin enables only what its terminal needs. Every terminal panel is a
// workspace: the user can split it into panes and open more terminal tabs, each
// its own stream session on the same route.
type TerminalConfig struct {
	Zoom   bool `json:"zoom,omitempty"`   // font-size +/- controls and Ctrl/⌘ +/-/0
	Search bool `json:"search,omitempty"` // scrollback find with match navigation
	// Controls re-parameterize the session and reconnect
	Controls []StreamControl `json:"controls,omitempty"`
	// MaxPanes caps the sessions open at once across all panes and tabs; 0 means
	// the core default (16) and 1 keeps the terminal to a single session.
	MaxPanes int `json:"maxPanes,omitempty"`
	// Snippets feeds the in-terminal snippet palette.
	Snippets *TerminalSnippets `json:"snippets,omitempty"`
	// Confirm lets the stream ask the user through a confirmation dialog
	// (TerminalBridge.Confirm). Only a stream that escapes everything else it
	// writes may declare it, so its upstream cannot open dialogs of its own.
	Confirm bool `json:"confirm,omitempty"`
	// Changes lets the stream report that it changed the connection's data
	// (TerminalBridge.Changed), so the connection's other panels refresh.
	// Like Confirm, only a stream that escapes everything else it writes may
	// declare it.
	Changes bool `json:"changes,omitempty"`
	// Shell declares what the stream runs. Only a TerminalShellPOSIX stream
	// gets text typed into it on the user's behalf when a session starts (the
	// shell folder hook); leave it empty unless every session is a POSIX shell,
	// not a device CLI, a database console or a Windows shell.
	Shell TerminalShell `json:"shell,omitempty"`
}

// TerminalShell names what a terminal stream runs.
type TerminalShell string

// TerminalShellPOSIX is an interactive POSIX shell (sh, bash, zsh).
const TerminalShellPOSIX TerminalShell = "posix"

// MaxTerminalPanes is the most sessions one terminal panel may hold open.
const MaxTerminalPanes = 16

// TerminalSnippets names the routes behind the terminal's snippet palette.
// ListRouteID is a GET route returning rows with id, name and body. RunRouteID,
// when set, is called with the snippet's id as {id} before the body is typed and
// returns the text to type as "command", so running one is permission-checked
// and audited; without it the listed body is typed as is.
type TerminalSnippets struct {
	ListRouteID string `json:"listRouteId"`
	RunRouteID  string `json:"runRouteId,omitempty"`
}

type CodeEditorConfig struct {
	Language       string            `json:"language,omitempty"`
	InitialContent string            `json:"initialContent,omitempty"`
	SaveRouteID    string            `json:"saveRouteId,omitempty"`
	SaveMethod     Method            `json:"saveMethod,omitempty"`
	SaveParams     map[string]string `json:"saveParams,omitempty"`
	SaveBodyKey    string            `json:"saveBodyKey,omitempty"`
	SaveExtra      map[string]any    `json:"saveExtra,omitempty"`
	// Watch is an optional StreamResource source pushing the current content; the
	// editor live-updates when clean and shows a notice when there are unsaved edits.
	Watch *DataSource `json:"watch,omitempty"`
	// RefreshField is the save-response key whose content resets the editor baseline.
	RefreshField string `json:"refreshField,omitempty"`
	// DryRunKey, with RefreshField, enables a Preview: the save body is sent with
	// this key set true and the returned content is diffed against the live baseline.
	DryRunKey string `json:"dryRunKey,omitempty"`
	// OriginalKey, when set, sends the content the editor loaded under this
	// body key, so the save route can refuse to overwrite a concurrent change:
	// the route answers ErrConflict (409) and skips the check when the body's
	// "force" is true (the editor's Overwrite).
	OriginalKey string `json:"originalKey,omitempty"`
	// SaveToast is success feedback shown after a save; SaveDismiss closes the host
	// dialog on success. Both are generic and apply to any save-capable panel.
	SaveToast   *SaveToast  `json:"saveToast,omitempty"`
	SaveDismiss SaveDismiss `json:"saveDismiss,omitempty"`
}

// SaveToast is optional success feedback for a save/apply. Detail may interpolate
// the save response via ${response.x}.
type SaveToast struct {
	Summary  string   `json:"summary,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Severity Severity `json:"severity,omitempty"`
}

// SaveDismiss selects what happens to a save panel's host surface after success.
type SaveDismiss string

const (
	SaveDismissNone  SaveDismiss = ""
	SaveDismissClose SaveDismiss = "close"
)

// StreamControl is a generic selector that re-parameterizes a panel: the chosen
// option value is sent as Param on the source and the stream reconnects. Options
// come from OptionsSource (a read route) or, if absent, the panel's own state.
// StreamControl is a picker that re-parameterizes a stream. Its choices are
// either fixed (Options) or listed by a route (OptionsSource); the first one
// is selected at first.
type StreamControl struct {
	Param         string      `json:"param"`
	Label         string      `json:"label,omitempty"`
	Options       []Option    `json:"options,omitempty"`
	OptionsSource *DataSource `json:"optionsSource,omitempty"`
}

// LogStreamConfig configures the log viewer: stream controls that re-parameterize
// the source and an optional "previous (crashed) logs" toggle. Since and Tail
// declare that the source honors the "since" (a duration such as "15m" or an
// RFC 3339 time) and "tail" (a line count or "all") params, so the viewer
// offers pickers for them.
type LogStreamConfig struct {
	Controls      []StreamControl `json:"controls,omitempty"`
	AllowPrevious bool            `json:"allowPrevious,omitempty"`
	Since         bool            `json:"since,omitempty"`
	Tail          bool            `json:"tail,omitempty"`
}

type DiffMode string

const (
	DiffSideBySide DiffMode = "side_by_side"
	DiffUnified    DiffMode = "unified"
)

type DiffConfig struct {
	Language          string   `json:"language,omitempty"`
	OriginalField     string   `json:"originalField,omitempty"`
	ModifiedField     string   `json:"modifiedField,omitempty"`
	OriginalLabel     string   `json:"originalLabel,omitempty"`
	ModifiedLabel     string   `json:"modifiedLabel,omitempty"`
	Mode              DiffMode `json:"mode,omitempty"`
	CollapseUnchanged bool     `json:"collapseUnchanged,omitempty"`
}

// DocumentConfig configures a document panel. ContentField names a string
// field of the payload to show as read-only text (highlighted by Language)
// instead of the JSON tree, e.g. a table's DDL.
type DocumentConfig struct {
	ContentField string `json:"contentField,omitempty"`
	Language     string `json:"language,omitempty"`
}

type QueryEditorConfig struct {
	Language          string            `json:"language,omitempty"`
	Label             string            `json:"label,omitempty"`
	ExecuteLabel      string            `json:"executeLabel,omitempty"`
	CancelLabel       string            `json:"cancelLabel,omitempty"`
	RunningLabel      string            `json:"runningLabel,omitempty"`
	EmptyText         string            `json:"emptyText,omitempty"`
	InitialQuery      string            `json:"initialQuery,omitempty"`
	CancelRouteID     string            `json:"cancelRouteId,omitempty"`
	CancelParams      map[string]string `json:"cancelParams,omitempty"`
	CompletionRouteID string            `json:"completionRouteId,omitempty"`
	CompletionParams  map[string]string `json:"completionParams,omitempty"`
	Exportable        bool              `json:"exportable,omitempty"`
	// Controls pick the stream params a console runs in, such as the database
	// or schema; a change reopens the stream. An option source may refer to
	// another control's value as ${control.<param>}.
	Controls []StreamControl `json:"controls,omitempty"`
	// RunAtCursor declares that the stream splits statements and honours the
	// request's cursor, so the editor can run only the statement under it.
	RunAtCursor bool `json:"runAtCursor,omitempty"`
	// Explain declares that the stream answers explain requests with a plan.
	Explain bool `json:"explain,omitempty"`
}

type HeaderDefault struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type HTTPClientConfig struct {
	ExecuteRouteID string          `json:"executeRouteId,omitempty"`
	Methods        []string        `json:"methods,omitempty"`
	DefaultMethod  string          `json:"defaultMethod,omitempty"`
	DefaultURL     string          `json:"defaultUrl,omitempty"`
	DefaultHeaders []HeaderDefault `json:"defaultHeaders,omitempty"`
	DefaultBody    string          `json:"defaultBody,omitempty"`
}

// RemoteDesktopConfig declares what a remote desktop stream supports. Resize:
// the remote session follows the panel size (RFB SetDesktopSize). Clipboard:
// the stream carries RFB cut text both ways; without it the toolbar still
// pastes by typing the text as keystrokes. ViewOnlyField names the boolean
// connection config field that makes the plugin drop all input, so the toolbar
// can show the desktop as view only instead of offering controls that do
// nothing.
type RemoteDesktopConfig struct {
	Resize        bool   `json:"resize,omitempty"`
	Clipboard     bool   `json:"clipboard,omitempty"`
	RepeaterID    string `json:"repeaterID,omitempty"`
	ViewOnlyField string `json:"viewOnlyField,omitempty"`
}

// Severity styles a badge.
type Severity string

const (
	SeverityInfo      Severity = "info"
	SeveritySuccess   Severity = "success"
	SeverityWarn      Severity = "warn"
	SeverityDanger    Severity = "danger"
	SeveritySecondary Severity = "secondary"
)

type Badge struct {
	Source   *DataSource `json:"source,omitempty"`
	Value    any         `json:"value,omitempty"`
	Severity Severity    `json:"severity,omitempty"`
}

// ResourceIdentity identifies a real, navigable resource exposed by a plugin.
// Put it under a row's RowRef key only when that row should open a resource
// detail view or feed ${resource.*} action params. Plain data rows should use
// their own fields plus ${record.*} instead of fabricating an identity.
// Scope is an optional outer container for hierarchies deeper than
// namespace/name.
type ResourceIdentity struct {
	Kind      string `json:"kind"`
	Scope     string `json:"scope,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	UID       string `json:"uid"`
}

// ResourceEventSynced is the Type of a control frame a watch route sends once
// it streams every change from now on; anything listed before may be stale.
const ResourceEventSynced = "synced"

// ResourceEvent is emitted by watch streams to patch a resource list.
type ResourceEvent struct {
	Type     string           `json:"type"`
	Ref      ResourceIdentity `json:"ref"`
	Resource any              `json:"resource,omitempty"`
}

// Panel is a renderable tab, detail panel, or dashboard cell.
type Panel struct {
	Key    string      `json:"key"`
	Label  string      `json:"label,omitempty"`
	Icon   Icon        `json:"icon,omitzero"`
	Type   PanelType   `json:"panel"`
	Source *DataSource `json:"source,omitempty"`
	Config PanelConfig `json:"config,omitempty"`
	// Variants switch the renderer/config without duplicating the logical tab.
	// The first variant whose VisibleWhen matches wins.
	Variants []PanelVariant `json:"variants,omitempty"`
	// VisibleWhen hides this panel unless the active row/resource data matches.
	VisibleWhen *Condition `json:"visibleWhen,omitempty"`
	// Span is a dashboard-only sizing hint.
	Span int `json:"span,omitempty"`
}

type PanelVariant struct {
	Type        PanelType   `json:"panel"`
	Config      PanelConfig `json:"config,omitempty"`
	VisibleWhen *Condition  `json:"visibleWhen,omitempty"`
}

// TreeGroup is a lazy connection-sidebar root. With Source it expands; without
// Source it opens ResourceKind or Ref directly.
type TreeGroup struct {
	Key          string            `json:"key"`
	Label        string            `json:"label"`
	Icon         Icon              `json:"icon,omitzero"`
	Source       DataSource        `json:"source,omitzero"`
	ResourceKind string            `json:"resourceKind,omitempty"`
	Ref          *ResourceIdentity `json:"ref,omitempty"`
	Badge        *Badge            `json:"badge,omitempty"`
}

// TreeNode is one node returned by a tree DataSource.
type TreeNode struct {
	Key            string            `json:"key"`
	Label          string            `json:"label"`
	Icon           Icon              `json:"icon,omitzero"`
	Ref            *ResourceIdentity `json:"ref,omitempty"`
	Leaf           bool              `json:"leaf,omitempty"`
	ChildrenSource *DataSource       `json:"childrenSource,omitempty"`
	Badge          *Badge            `json:"badge,omitempty"`
	// ResourceKind opens a resource list instead of a single-resource detail.
	ResourceKind string `json:"resourceKind,omitempty"`
	// ListParams merge into the resource list DataSource params.
	ListParams map[string]string `json:"listParams,omitempty"`
	// Data carries row fields for status badges and action gating.
	Data map[string]any `json:"data,omitempty"`
}

// OpenTarget selects where an action's result surfaces.
type OpenTarget string

const (
	OpenView   OpenTarget = "view"
	OpenDock   OpenTarget = "dock"
	OpenDialog OpenTarget = "dialog"
	// OpenURL opens the route-returned URL in a new browser tab.
	OpenURL OpenTarget = "url"
)

// ConfirmNote is a confirm-dialog sentence shown when When, evaluated over the
// action's input values, matches.
type ConfirmNote struct {
	When *Condition `json:"when"`
	Text string     `json:"text"`
}

// Action is a UI affordance over a route.
type Action struct {
	ID      string            `json:"id"`
	Label   string            `json:"label"`
	Icon    Icon              `json:"icon,omitzero"`
	RouteID string            `json:"routeId"`
	Params  map[string]string `json:"params,omitempty"`
	Body    map[string]any    `json:"body,omitempty"`
	// Risk is a presentation hint only: it raises the risk the browser shows
	// and confirms this action with above its route's, e.g. a destructive
	// "Drop replica" over a write "exec" route, and never lowers it. It is not
	// a protection: authorization, audit and which routes the AI tools may
	// call (and whether they ask first) all follow the route's Risk. To guard
	// an operation, give it a route with the right Risk or CriticalWhen.
	Risk        RiskLevel `json:"risk,omitempty"`
	Confirm     bool      `json:"confirm,omitempty"`
	ConfirmText string    `json:"confirmText,omitempty"`
	// ConfirmNotes are sentences the confirm dialog adds after ConfirmText
	// when the action's input matches, e.g. "Its disks are replaced." only
	// with overwrite on.
	ConfirmNotes []ConfirmNote `json:"confirmNotes,omitempty"`
	// Target names the row or resource an action applies to in its confirm
	// dialog and result toasts, e.g. "session ${record.pid} (${record.usename})".
	// ConfirmPhrase is what the user types to confirm a critical or privileged
	// action (default: the resource name). Both, and ConfirmText, interpolate
	// ${record.x} and ${resource.x}.
	Target        string         `json:"target,omitempty"`
	ConfirmPhrase string         `json:"confirmPhrase,omitempty"`
	OnSuccess     *ActionSuccess `json:"onSuccess,omitempty"`
	// OpenDock/OpenDialog opens a panel in the workspace dock or a modal.
	Open  OpenTarget `json:"open,omitempty"`
	Panel PanelType  `json:"panel,omitempty"`
	// Config is the panel config for dock/dialog-opened panels.
	Config PanelConfig `json:"config,omitempty"`
	// EnabledWhen disables the button unless active-row fields match.
	EnabledWhen *Condition `json:"enabledWhen,omitempty"`
	// VisibleWhen hides the action unless active-row fields match.
	VisibleWhen *Condition `json:"visibleWhen,omitempty"`
	// IconOnly renders the button as its icon alone; Label becomes the tooltip.
	IconOnly bool `json:"iconOnly,omitempty"`
	// Group clusters actions into a labeled dropdown.
	Group string `json:"group,omitempty"`
	// Bulk allows the action to run against multiple selected row targets.
	Bulk bool `json:"bulk,omitempty"`
	// Noun names what the action acts on, so a selection reads "Terminate 3
	// sessions" rather than "3 items". With a Noun, ConfirmText states the
	// consequence; the dialog asks the question ("Terminate 3 sessions?").
	Noun *Noun `json:"noun,omitempty"`
	// Verb is the label's verb phrase when the label is not "<verb> <noun>",
	// e.g. "Cancel the queries of" for "Cancel query" on sessions.
	Verb string `json:"verb,omitempty"`
	// ConfirmTextOne is the consequence for a single target when ConfirmText
	// reads in the plural ("The backend is killed." vs "Backends are killed.").
	ConfirmTextOne string `json:"confirmTextOne,omitempty"`
	// SuccessText is the toast after the action succeeds, for a label the
	// default "<noun> <past-tense verb>" wording cannot read ("Trigger now":
	// "Job started from ${resource.name}"). It interpolates like Target and
	// words a single target; a selection keeps the counted wording.
	SuccessText string `json:"successText,omitempty"`
	// PromptInput makes a panel-opening action (Open dock/dialog) ask for its
	// route's Input first and pass the answers to the panel source as params,
	// e.g. the image reference of a pull that streams its progress.
	PromptInput bool `json:"promptInput,omitempty"`
	// Preview lists what a confirmed action will affect before the user agrees,
	// e.g. the volumes a prune deletes: the confirm dialog loads it and reads
	// "3 volumes, 1.2 GiB will be freed" above a compact list of the rows. The
	// confirm posts exactly the listed ids (see PreviewIDs), so the route acts
	// on what the user reviewed and nothing that became eligible since.
	Preview *ActionPreview `json:"preview,omitempty"`
}

// ActionPreview is the read-only list behind a confirm. Each row shows
// LabelField (default "name") and DetailField; SizeField, when set, is summed
// as bytes into the summary. IDField (default "id") is what the confirm posts.
type ActionPreview struct {
	Source      DataSource `json:"source"`
	IDField     string     `json:"idField,omitempty"`
	LabelField  string     `json:"labelField,omitempty"`
	DetailField string     `json:"detailField,omitempty"`
	SizeField   string     `json:"sizeField,omitempty"`
	// Done is the outcome's past tense, e.g. "removed" in "2 removed,
	// 1 skipped: now in use"; empty reads "done".
	Done string `json:"done,omitempty"`
	// EmptyText replaces the list when nothing would be affected; the confirm
	// is then disabled.
	EmptyText string `json:"emptyText,omitempty"`
}

// Noun is a thing's singular and plural form, chosen by count.
type Noun struct {
	One   string `json:"one"`
	Other string `json:"other"`
}

// NavigateTarget is where the UI moves after an action succeeds.
type NavigateTarget string

// NavigateList returns from a resource detail to its list.
const NavigateList NavigateTarget = "list"

type ActionSuccess struct {
	SelectTab string `json:"selectTab,omitempty"`
	// Navigate moves the workbench after success.
	Navigate NavigateTarget `json:"navigate,omitempty"`
	Effects  []ActionEffect `json:"effects,omitempty"`
}

func (a *ActionSuccess) effects() []ActionEffect {
	if a == nil {
		return nil
	}
	return a.Effects
}

type ActionEffectType string

const (
	ActionEffectTerminalInput ActionEffectType = "terminal_input"
	ActionEffectOpenPanel     ActionEffectType = "open_panel"
)

type ActionEffect struct {
	Type          ActionEffectType     `json:"type"`
	TerminalInput *TerminalInputEffect `json:"terminalInput,omitempty"`
	OpenPanel     *OpenPanelEffect     `json:"openPanel,omitempty"`
}

// OpenPanelEffect opens a panel after an action succeeds; source params may
// interpolate the action's JSON result via ${response.x}, so a route's output can
// drive a follow-up panel (create a resource, then open a terminal into it).
type OpenPanelEffect struct {
	Open   OpenTarget  `json:"open"` // dock or dialog
	Panel  PanelType   `json:"panel"`
	Title  string      `json:"title,omitempty"`
	Icon   Icon        `json:"icon,omitzero"`
	Source *DataSource `json:"source,omitempty"`
	Config PanelConfig `json:"config,omitempty"`
}

type TerminalInputEffect struct {
	Tab           string `json:"tab,omitempty"`
	Text          string `json:"text,omitempty"`
	ResultField   string `json:"resultField,omitempty"`
	AppendNewline bool   `json:"appendNewline,omitempty"`
}

// Stream is a long-lived channel a panel binds to, pointing at a WS route.
type Stream struct {
	ID      string     `json:"id"`
	Kind    StreamKind `json:"kind"`
	RouteID string     `json:"routeId"`
	// History is how much of a metrics stream's recent samples the core keeps
	// per session and replays as a backfill when a viewer subscribes, so charts
	// reopen with their past instead of an empty axis. Zero means
	// DefaultMetricsHistory; NoMetricsHistory turns it off.
	History time.Duration `json:"history,omitempty"`
}

// HeaderSpec configures a resource DetailView header. Detail actions live in
// ResourceActions.Detail, not here.
type HeaderSpec struct {
	Title       string `json:"title,omitempty"`
	StatusField string `json:"statusField,omitempty"`
	// Severities colors the status badge by value (same value->severity map as a
	// badge Column); unmapped values stay neutral.
	Severities map[string]Severity `json:"severities,omitempty"`
}

// ResourceActions groups action IDs by render surface.
type ResourceActions struct {
	Toolbar    []string `json:"toolbar,omitempty"`    // list toolbar, no row context (create, prune)
	Row        []string `json:"row,omitempty"`        // bulk over selected rows (delete); implies Selectable
	Detail     []string `json:"detail,omitempty"`     // the one open resource, in its detail header
	Selectable bool     `json:"selectable,omitempty"` // row checkboxes without a row bar; Row implies it
}

// DetailView is opened when a resource row is clicked.
type DetailView struct {
	Header     HeaderSpec `json:"header"`
	DefaultTab string     `json:"defaultTab,omitempty"`
	Tabs       []Panel    `json:"tabs"`
}

// ResourceType is a managed object type: columns, actions, detail.
type ResourceType struct {
	Kind  string      `json:"kind"`
	Title string      `json:"title"`
	List  DataSource  `json:"list"`
	Watch *DataSource `json:"watch,omitempty"`
	// Columns are the static list columns. Leave empty and set ColumnsSource to
	// derive columns at runtime (e.g. a CRD's own printer columns).
	Columns []Column `json:"columns"`
	// ColumnsSource is an optional route returning column definitions (rows with
	// name/label) for lists whose columns are only known at runtime. The list's
	// scoping params are merged in, so one generic type can serve many shapes.
	ColumnsSource *DataSource `json:"columnsSource,omitempty"`
	// Controls re-parameterize the list and its watch, as on TableConfig.
	Controls []TableControl `json:"controls,omitempty"`
	// Actions groups this resource's actions by render surface (toolbar / row /
	// detail). The single action contract for a resource.
	Actions ResourceActions `json:"actions,omitzero"`
	Detail  DetailView      `json:"detail"`
}

// ScopeControl names the scope filter's input widget.
type ScopeControl string

const (
	ScopeSelect       ScopeControl = "select" // default
	ScopeAutoComplete ScopeControl = "autocomplete"
	ScopeSearch       ScopeControl = "search"
	ScopeToggle       ScopeControl = "toggle" // on sets the first Option's value
)

// ScopeSeparator joins multiselect scope values in one route param.
const ScopeSeparator = ","

// ScopeFilter is a global selector injected into read and stream route params.
type ScopeFilter struct {
	Param         string         `json:"param"`
	Label         string         `json:"label"`
	Icon          Icon           `json:"icon,omitzero"`
	Control       ScopeControl   `json:"control,omitempty"`
	Multiple      bool           `json:"multiple,omitempty"`
	AllowCustom   bool           `json:"allowCustom,omitempty"`
	DisableSearch bool           `json:"disableSearch,omitempty"`
	OptionsSource *DataSource    `json:"optionsSource,omitempty"`
	WatchSource   *DataSource    `json:"watchSource,omitempty"`
	Options       []FilterOption `json:"options,omitempty"`
	ValueField    string         `json:"valueField,omitempty"`
	LabelField    string         `json:"labelField,omitempty"`
	AllLabel      string         `json:"allLabel,omitempty"`
	DefaultValue  string         `json:"defaultValue,omitempty"`
	// HideWithoutChoice hides the filter while its loaded options offer
	// nothing beyond AllLabel's entry, and drops a remembered value they no
	// longer list.
	HideWithoutChoice bool `json:"hideWithoutChoice,omitempty"`
}

type FilterOption struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

// Threshold sets an optional WarnAt or CriticalAt; nil leaves it unset, so a
// threshold of 0 (no free space, no healthy replicas) can be expressed.
func Threshold(v float64) *float64 { return &v }
