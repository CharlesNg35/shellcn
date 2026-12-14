import type { DataSource, Icon, Method, RiskLevel, SortKey } from "./core";
import type { Condition, Option, Schema } from "./schema";

export const PanelType = {
  Terminal: "terminal",
  FileBrowser: "file_browser",
  Table: "table",
  Metrics: "metrics",
  LogStream: "log_stream",
  CodeEditor: "code_editor",
  Diff: "diff",
  Document: "document",
  QueryEditor: "query_editor",
  RemoteDesktop: "remote_desktop",
  Form: "form",
  Enroll: "enroll",
  ObjectDetail: "object_detail",
  Timeline: "timeline",
  TaskProgress: "task_progress",
  Split: "split",
  Canvas: "canvas",
  Wasm: "wasm",
  WebProxy: "web_proxy",
  Graph: "graph",
  Trace: "trace",
  KV: "kv",
  HTTPClient: "http_client",
  Dashboard: "dashboard",
} as const;

export const KNOWN_PANEL_TYPES = Object.values(PanelType);

export type KnownPanelType = (typeof PanelType)[keyof typeof PanelType];

export type PanelType = KnownPanelType | (string & {});

export const StreamKind = {
  Terminal: "terminal",
  Logs: "logs",
  Query: "query",
  Desktop: "desktop",
  Metrics: "metrics",
  Task: "task",
  Canvas: "canvas",
  Resource: "resource",
} as const;
export type StreamKind = (typeof StreamKind)[keyof typeof StreamKind];

export const ColumnType = {
  Text: "text",
  Badge: "badge",
  Bytes: "bytes",
  DateTime: "datetime",
  RelativeTime: "relative_time",
  Duration: "duration",
  Number: "number",
  Percent: "percent",
  Bool: "bool",
  Json: "json",
  Icon: "icon",
  List: "list",
} as const;
export type ColumnType = (typeof ColumnType)[keyof typeof ColumnType];

export const ColumnEditor = {
  Text: "text",
  Textarea: "textarea",
  Number: "number",
  Toggle: "toggle",
  Select: "select",
  Json: "json",
} as const;
export type ColumnEditor = (typeof ColumnEditor)[keyof typeof ColumnEditor];

export const Severity = {
  Info: "info",
  Success: "success",
  Warn: "warn",
  Danger: "danger",
  Secondary: "secondary",
} as const;
export type Severity = (typeof Severity)[keyof typeof Severity];

export interface Column {
  key: string;
  label: string;
  sortable?: boolean;
  type?: ColumnType;
  width?: string;
  editable?: boolean;
  editor?: ColumnEditor;
  options?: Option[];
  readOnly?: boolean;
  nullable?: boolean;
  precision?: number;
  severities?: Record<string, Severity>;
  filterable?: boolean;
  filterOps?: FilterOp[];
  dataType?: string;
  primaryKey?: boolean;
  foreignKey?: string;
  redacted?: boolean;
  // reveal is a route returning {"value"} for one row's redacted cell.
  reveal?: string;
  revealParams?: Record<string, string>;
  minWidth?: string;
  maxWidth?: string;
  priority?: ColumnPriority;
  truncate?: TruncateMode;
  textKey?: string;
}

export const ColumnPriority = { High: "high", Low: "low" } as const;
export type ColumnPriority =
  (typeof ColumnPriority)[keyof typeof ColumnPriority];

export const TruncateMode = { End: "end", Middle: "middle" } as const;
export type TruncateMode = (typeof TruncateMode)[keyof typeof TruncateMode];

export const FilterOp = {
  Eq: "eq",
  Ne: "ne",
  Contains: "contains",
  NotContains: "notcontains",
  Starts: "starts",
  Ends: "ends",
  Gt: "gt",
  Gte: "gte",
  Lt: "lt",
  Lte: "lte",
  Null: "null",
  NotNull: "notnull",
} as const;
export type FilterOp = (typeof FilterOp)[keyof typeof FilterOp];

export interface ColumnFilter {
  field: string;
  op: FilterOp;
  value?: string;
}

export interface SQLCopy {
  quote: "double" | "backtick";
  table: string[];
}

export const RowClickAction = {
  Navigate: "navigate",
  Detail: "detail",
  Select: "select",
  None: "none",
} as const;
export type RowClickAction =
  (typeof RowClickAction)[keyof typeof RowClickAction];

export const TableControlType = {
  Toggle: "toggle",
  Select: "select",
} as const;
export type TableControlType =
  (typeof TableControlType)[keyof typeof TableControlType];

export interface TableControl {
  param: string;
  label: string;
  type?: TableControlType;
  on?: string;
  default?: string;
  options?: { value: string; label?: string }[];
}

// Rows shown as a hierarchy: the source's rows are the roots; a row's children
// come from the same source with `parentParam` set to its `idKey` value. The
// SDK always projects `parentParam` (plugin.DefaultTreeParentParam when the
// plugin declares none). `whenParam` limits the tree to while that control is on.
export interface TableTree {
  idKey: string;
  hasChildrenKey?: string;
  parentParam: string;
  whenParam?: string;
}

export interface TablePanelConfig {
  columns?: Column[];
  columnsSource?: DataSource;
  watch?: DataSource;
  refreshIntervalMs?: number;
  controls?: TableControl[];
  tree?: TableTree;
  defaultSort?: SortKey;
  actionIds?: string[];
  rowActionIds?: string[];
  menuActionIds?: string[];
  inlineActionIds?: string[];
  selectable?: boolean;
  editable?: boolean;
  rowKey?: string[];
  insert?: DataSource;
  update?: DataSource;
  delete?: DataSource;
  emptyText?: string;
  note?: string;
  stagedEdits?: boolean;
  sqlCopy?: SQLCopy;
  hiddenColumns?: string[];
  exportable?: boolean;
  rowClick?: RowClickAction;
  compact?: boolean;
}

export interface FileBrowserConfig {
  pathParam?: string;
  routes?: FileBrowserRoutes;
  upload?: FileUploadConfig;
  writable?: boolean;
  controls?: StreamControl[];
}

export interface FileBrowserRoutes {
  read?: string;
  download?: string;
  write?: string;
  mkdir?: string;
  rename?: string;
  delete?: string;
  move?: string;
  copy?: string;
  chmod?: string;
  chown?: string;
  archive?: string;
  search?: string;
  // Protocol facts for the path param, as titled label/value sections.
  details?: string;
  // A time-limited direct URL for the file, from an "expiry" in seconds.
  link?: string;
}

export interface FileDetailRow {
  label: string;
  value: string;
  mono?: boolean;
  // value is an RFC 3339 time, shown in the user's date format.
  time?: boolean;
}

export interface FileDetailSection {
  title: string;
  rows: FileDetailRow[];
}

export interface FileLink {
  url: string;
  expiresIn: number;
}

export interface FileUploadConfig {
  routeId?: string;
  fieldName?: string;
  multiple?: boolean;
  maxBytes?: number;
  // The route accepts keep_both=1 and answers {names}: "exclusive" reserves
  // the copy's name with an exclusive create, "checked" only re-checks it.
  keepBoth?: KeepBothMode;
}

export type KeepBothMode = "exclusive" | "checked";

export const FileOperation = {
  Move: "move",
  Copy: "copy",
} as const;

export type FileOperation = (typeof FileOperation)[keyof typeof FileOperation];

export interface SaveToast {
  summary?: string;
  detail?: string;
  severity?: Severity;
}

export const SaveDismiss = { Close: "close" } as const;
export type SaveDismiss = (typeof SaveDismiss)[keyof typeof SaveDismiss] | "";

export interface FormPanelConfig {
  submitRouteId?: string;
  submitMethod?: Exclude<Method, "GET" | "WS">;
  submitLabel?: string;
  params?: Record<string, string>;
  saveToast?: SaveToast;
  saveDismiss?: SaveDismiss;
}

export interface CodeEditorConfig {
  language?: string;
  initialContent?: string;
  saveRouteId?: string;
  saveMethod?: Exclude<Method, "GET" | "WS">;
  saveParams?: Record<string, string>;
  saveBodyKey?: string;
  saveExtra?: Record<string, unknown>;
  watch?: DataSource;
  refreshField?: string;
  dryRunKey?: string;
  originalKey?: string;
  saveToast?: SaveToast;
  saveDismiss?: SaveDismiss;
}

export interface StreamControl {
  param: string;
  label?: string;
  // Fixed choices; otherwise optionsSource lists them. The first is selected.
  options?: Option[];
  optionsSource?: DataSource;
}

export interface LogStreamConfig {
  controls?: StreamControl[];
  allowPrevious?: boolean;
  since?: boolean;
  tail?: boolean;
}

export const DiffMode = {
  SideBySide: "side_by_side",
  Unified: "unified",
} as const;
export type DiffMode = (typeof DiffMode)[keyof typeof DiffMode];

export interface DiffPanelConfig {
  language?: string;
  originalField?: string;
  modifiedField?: string;
  originalLabel?: string;
  modifiedLabel?: string;
  mode?: DiffMode;
  collapseUnchanged?: boolean;
}

// A document panel shows the payload as a JSON tree, or the string field named
// by contentField as read-only text highlighted as `language`.
export interface DocumentPanelConfig {
  contentField?: string;
  language?: string;
}

export interface QueryEditorConfig {
  language?: string;
  label?: string;
  executeLabel?: string;
  cancelLabel?: string;
  runningLabel?: string;
  emptyText?: string;
  initialQuery?: string;
  cancelRouteId?: string;
  cancelParams?: Record<string, string>;
  completionRouteId?: string;
  completionParams?: Record<string, string>;
  exportable?: boolean | null;
  controls?: StreamControl[];
  runAtCursor?: boolean;
  explain?: boolean;
}

export interface GraphPanelConfig {
  layout?: GraphLayout;
  fitView?: boolean;
  expandRouteId?: string;
  expandParam?: string;
  exportable?: boolean;
}

export const GraphLayout = {
  Grid: "grid",
  Manual: "manual",
} as const;
export type GraphLayout = (typeof GraphLayout)[keyof typeof GraphLayout];

export interface TracePanelConfig {
  serviceField?: string;
}

export interface MetricStat {
  key: string;
  label?: string;
  unit?: string;
}

export interface MetricGauge {
  key: string;
  label?: string;
  unit?: string;
  max?: number;
  warnAt?: number;
  criticalAt?: number;
  // lowerIsWorse makes a value at or below the thresholds the bad one.
  lowerIsWorse?: boolean;
}

export interface MetricSeries {
  key: string;
  label?: string;
  unit?: string;
  group?: string;
  warnAt?: number;
  criticalAt?: number;
  // lowerIsWorse makes a value at or below the thresholds the bad one.
  lowerIsWorse?: boolean;
  // thresholdOf makes warnAt/criticalAt percentages of this sample field; a
  // sample without it draws no threshold lines.
  thresholdOf?: string;
}

export interface MetricsPanelConfig {
  stats?: MetricStat[];
  gauges?: MetricGauge[];
  usage?: MetricUsage[];
  series?: MetricSeries[];
}

export interface TerminalSnippetsConfig {
  listRouteId: string;
  runRouteId?: string;
}

export interface TerminalPanelConfig {
  zoom?: boolean;
  search?: boolean;
  controls?: StreamControl[];
  maxPanes?: number;
  // The stream may ask for confirmations through a dialog (an OSC frame).
  confirm?: boolean;
  // The stream reports commands that changed data (an OSC frame), so the
  // connection's other panels refresh.
  changes?: boolean;
  snippets?: TerminalSnippetsConfig;
  // "posix": every session is a POSIX shell, so text may be typed into it
  // when it starts.
  shell?: "posix";
}

export interface KVPanelConfig {
  createRouteId?: string;
  readRouteId?: string;
  writeRouteId?: string;
  deleteRouteId?: string;
  keyParam?: string;
  writable?: boolean;
  valueTypes?: string[];
  delimiter?: string;
  membersRouteId?: string;
  memberWriteRouteId?: string;
  memberDeleteRouteId?: string;
  expireRouteId?: string;
  renameRouteId?: string;
  copyRouteId?: string;
  originalKey?: string;
}

export interface HTTPClientConfig {
  executeRouteId?: string;
  methods?: string[];
  defaultMethod?: string;
  defaultUrl?: string;
  defaultHeaders?: Array<{ key: string; value: string }>;
  defaultBody?: string;
}

export interface RemoteDesktopPanelConfig {
  resize?: boolean;
  clipboard?: boolean;
  repeaterID?: string;
  // Boolean connection config field that makes the gateway drop all input.
  viewOnlyField?: string;
}

export interface ObjectDetailField {
  key: string;
  label?: string;
  type?: ColumnType;
  usage?: UsageSpec;
  copy?: boolean;
  unit?: string;
  precision?: number;
  emptyText?: string;
  redacted?: boolean;
  reveal?: string;
  severities?: Record<string, Severity>;
}

export interface UsageSpec {
  percentKey?: string;
  usedKey?: string;
  totalKey?: string;
  usedType?: ColumnType;
  totalType?: ColumnType;
  unit?: string;
  totalLabel?: string;
  warnAt?: number;
  criticalAt?: number;
  // lowerIsWorse makes a value at or below the thresholds the bad one.
  lowerIsWorse?: boolean;
}

export type MetricUsage = ObjectDetailField;

export const SectionLayout = {
  List: "list",
  Stats: "stats",
  Facts: "facts",
} as const;
export type SectionLayout = (typeof SectionLayout)[keyof typeof SectionLayout];

export interface ObjectDetailSection {
  title?: string;
  layout?: SectionLayout;
  fields?: ObjectDetailField[];
}

export interface ObjectDetailPanelConfig {
  sections?: ObjectDetailSection[];
  rawToggle?: boolean;
  watch?: DataSource;
}

export interface TimelinePanelConfig {
  timestampField?: string;
  titleField?: string;
  bodyField?: string;
  severityField?: string;
  iconField?: string;
  resourceField?: string;
  emptyText?: string;
  refreshIntervalMs?: number;
  watch?: DataSource;
}

export interface TaskProgressPanelConfig {
  title?: string;
  cancelRouteId?: string;
  retryRouteId?: string;
}

export interface PanelVariant {
  panel: PanelType;
  config?: Record<string, unknown>;
  visibleWhen?: Condition;
}

export interface DashboardCell {
  key: string;
  label?: string;
  icon?: Icon;
  panel: PanelType;
  source?: DataSource;
  config?: Record<string, unknown>;
  variants?: PanelVariant[];
  visibleWhen?: Condition;
  span?: number;
}

export interface SplitChildPanel extends DashboardCell {
  size?: number;
  minSize?: number;
}

export interface SplitPanelConfig {
  orientation?: SplitOrientation;
  panels?: SplitChildPanel[];
}

export const SplitOrientation = {
  Horizontal: "horizontal",
  Vertical: "vertical",
} as const;
export type SplitOrientation =
  (typeof SplitOrientation)[keyof typeof SplitOrientation];

export interface CanvasPanelConfig {
  width?: number;
  height?: number;
  scaleMode?: CanvasScaleMode;
  minScale?: number;
  maxScale?: number;
  hidpi?: boolean;
  interactive?: boolean;
  keyboard?: boolean;
  pointer?: boolean;
  wheelMode?: CanvasWheelMode;
  resizeEvents?: boolean;
  background?: string;
  focusOnPointer?: boolean;
  ariaLabel?: string;
  instructions?: string;
}

export const CanvasScaleMode = {
  Resize: "resize",
  Fit: "fit",
  Scroll: "scroll",
} as const;
export type CanvasScaleMode =
  (typeof CanvasScaleMode)[keyof typeof CanvasScaleMode];

export const CanvasWheelMode = {
  Auto: "auto",
  Capture: "capture",
  Modified: "modified",
  None: "none",
} as const;
export type CanvasWheelMode =
  (typeof CanvasWheelMode)[keyof typeof CanvasWheelMode];

export const WasmRuntime = {
  Go: "go",
  Generic: "generic",
} as const;
export type WasmRuntime = (typeof WasmRuntime)[keyof typeof WasmRuntime];

export type WasmScaleMode = CanvasScaleMode;

export interface WasmAsset {
  path: string;
  mime?: string;
  source: DataSource;
}

export interface WasmBoot {
  scripts?: string[];
}

export interface WasmCapabilities {
  audio?: boolean;
  fullscreen?: boolean;
  pointerLock?: boolean;
  gamepad?: boolean;
}

export interface WasmBridgeRoute {
  routeId: string;
  method?: Exclude<Method, "WS">;
  params?: Record<string, string>;
}

export interface WasmBridgeStream {
  routeId: string;
  params?: Record<string, string>;
}

export interface WasmBridge {
  routes?: WasmBridgeRoute[];
  streams?: WasmBridgeStream[];
}

export interface WasmPanelConfig {
  entry: string;
  runtime?: WasmRuntime;
  boot?: WasmBoot;
  assets?: WasmAsset[];
  width?: number;
  height?: number;
  scaleMode?: WasmScaleMode;
  capabilities?: WasmCapabilities;
  bridge?: WasmBridge;
  ariaLabel?: string;
  instructions?: string;
}

export const WebProxyCapability = {
  Clipboard: "clipboard",
  Downloads: "downloads",
  Fullscreen: "fullscreen",
  Popups: "popups",
} as const;
export type WebProxyCapability =
  (typeof WebProxyCapability)[keyof typeof WebProxyCapability];

export interface WebProxyPanelConfig {
  path?: string;
  capabilities?: WebProxyCapability[];
  openExternal?: boolean;
  inlineToolbar?: boolean;
  ariaLabel?: string;
  instructions?: string;
}

export interface Badge {
  source?: DataSource;
  value?: string | number;
  severity?: Severity;
}

// ResourceIdentity marks a row/tree node as a real navigable resource. Plain
// table rows use their own fields and record-context params instead.
export interface ResourceIdentity {
  kind: string;
  scope?: string;
  namespace?: string;
  name: string;
  uid: string;
}

export interface ActionSuccess {
  selectTab?: string;
  navigate?: NavigateTarget;
  effects?: ActionEffect[];
}

export const ActionEffectType = {
  TerminalInput: "terminal_input",
  OpenPanel: "open_panel",
} as const;
export type ActionEffectType =
  (typeof ActionEffectType)[keyof typeof ActionEffectType];

export interface ActionEffect {
  type: ActionEffectType;
  terminalInput?: TerminalInputEffect;
  openPanel?: OpenPanelEffect;
}

export interface TerminalInputEffect {
  tab?: string;
  text?: string;
  resultField?: string;
  appendNewline?: boolean;
}

export interface OpenPanelEffect {
  open: OpenTarget;
  panel: PanelType;
  title?: string;
  icon?: Icon;
  source?: DataSource;
  config?: Record<string, unknown>;
}

export const NavigateTarget = {
  List: "list",
} as const;
export type NavigateTarget =
  (typeof NavigateTarget)[keyof typeof NavigateTarget];

export interface Action {
  id: string;
  label: string;
  icon?: Icon;
  routeId: string;
  method?: Method;
  params?: Record<string, string>;
  body?: Record<string, unknown>;
  risk: RiskLevel;
  critical?: boolean;
  // criticalWhen makes the action critical only for input matching it.
  criticalWhen?: Condition;
  requiresConfirm: boolean;
  confirmText?: string;
  // confirmNotes: sentences added to the confirm text when the input matches.
  confirmNotes?: { when: Condition; text: string }[];
  target?: string;
  confirmPhrase?: string;
  input?: Schema;
  onSuccess?: ActionSuccess;
  open?: OpenTarget;
  panel?: PanelType;
  config?: Record<string, unknown>;
  enabledWhen?: Condition;
  visibleWhen?: Condition;
  iconOnly?: boolean;
  group?: string;
  bulk?: boolean;
  noun?: Noun;
  verb?: string;
  confirmTextOne?: string;
  successText?: string;
  promptInput?: boolean;
  preview?: ActionPreview;
  // showOnce lists result paths holding a secret shown to the user once.
  showOnce?: string[];
}

// ActionPreview lists what a confirmed action will affect, inside its confirm.
export interface ActionPreview {
  source: DataSource;
  idField?: string;
  labelField?: string;
  detailField?: string;
  sizeField?: string;
  done?: string;
  emptyText?: string;
}

// PreviewOutcome is a previewed action's per-item report.
export interface PreviewOutcome {
  ok: boolean;
  done: string[];
  skipped?: { id: string; name?: string; reason: string }[];
}

export interface Noun {
  one: string;
  other: string;
}

export const OpenTarget = {
  View: "view",
  Dock: "dock",
  Dialog: "dialog",
  Url: "url",
} as const;
export type OpenTarget = (typeof OpenTarget)[keyof typeof OpenTarget];

export interface Stream {
  id: string;
  kind: StreamKind;
  routeId: string;
}

export interface Tab {
  key: string;
  label: string;
  icon?: Icon;
  panel: PanelType;
  source?: DataSource;
  config?: Record<string, unknown>;
  variants?: PanelVariant[];
  visibleWhen?: Condition;
  span?: number;
}

export interface DashboardPanelConfig {
  cells: DashboardCell[];
}

export interface PanelConfigProperty {
  type: PanelConfigPropertyType;
  items?: PanelConfigProperty;
  properties?: Record<string, PanelConfigProperty>;
  enum?: string[];
  required?: string[];
}

export interface PanelConfigSchema {
  type: typeof PanelConfigPropertyType.Object;
  properties?: Record<string, PanelConfigProperty>;
  required?: string[];
}

export const PanelConfigPropertyType = {
  String: "string",
  Number: "number",
  Boolean: "boolean",
  Object: "object",
  Array: "array",
} as const;
export type PanelConfigPropertyType =
  (typeof PanelConfigPropertyType)[keyof typeof PanelConfigPropertyType];

// A row is a map of its data fields plus envelope keys the framework reads
// (the SDK's RowRef, RowKey and RowLinks). Each envelope key starts with NUL,
// which no data field name can contain, so a user column named "ref" or "key"
// never collides with the envelope. Read and write the envelope only through
// the helpers below.
export type Row = Record<string, unknown>;

export const ROW_REF = "\u0000ref";
export const ROW_KEY = "\u0000key";
export const ROW_LINKS = "\u0000links";

export function isRowMeta(key: string): boolean {
  return key.startsWith("\u0000");
}

export function rowRef(
  row: Row | null | undefined,
): ResourceIdentity | undefined {
  return (row?.[ROW_REF] as ResourceIdentity | undefined) ?? undefined;
}

export function rowKey(
  row: Row | null | undefined,
): Record<string, unknown> | undefined {
  return row?.[ROW_KEY] as Record<string, unknown> | undefined;
}

export function rowLinks(
  row: Row | null | undefined,
): Record<string, ResourceIdentity> | undefined {
  return row?.[ROW_LINKS] as Record<string, ResourceIdentity> | undefined;
}

// withRowRef returns a copy of row that opens ref.
export function withRowRef(
  row: Row,
  ref: ResourceIdentity | null | undefined,
): Row {
  return ref ? { ...row, [ROW_REF]: ref } : row;
}

export interface FileEntry {
  name: string;
  path: string;
  isDir: boolean;
  size?: number;
  mime?: string;
  modTime?: string;
  mode?: string;
  symlink?: string;
  owner?: string;
  group?: string;
}

export interface FileSearchResult {
  items: FileEntry[];
  truncated?: boolean;
  reason?: "results" | "folders" | "depth" | "time";
  scanned: number;
}

export interface FileContent {
  path: string;
  mime?: string;
  encoding?: FileContentEncoding;
  content?: string;
  url?: string;
  size?: number;
  truncated?: boolean;
}

export const FileContentEncoding = {
  UTF8: "utf8",
  Base64: "base64",
  Url: "url",
  Binary: "binary",
} as const;
export type FileContentEncoding =
  (typeof FileContentEncoding)[keyof typeof FileContentEncoding];
