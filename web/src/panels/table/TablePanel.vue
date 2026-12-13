<script setup lang="ts">
import { exactNumber, numericError } from "@/lib/exactNumber";
import { rowKey, rowLinks, rowRef, withRowRef } from "@/types/projection";
import {
  computed,
  nextTick,
  onActivated,
  onDeactivated,
  onUnmounted,
  reactive,
  ref,
  shallowRef,
  useTemplateRef,
  watch as vueWatch,
} from "vue";
import {
  useDocumentVisibility,
  useIntervalFn,
  useResizeObserver,
} from "@vueuse/core";
import DataTable, {
  type DataTableCellEditCompleteEvent,
  type DataTableCellEditInitEvent,
  type DataTablePageEvent,
  type DataTableRowClickEvent,
  type DataTableRowContextMenuEvent,
  type DataTableSortEvent,
  type DataTableSortMeta,
} from "primevue/datatable";
import Column from "primevue/column";
import Dialog from "primevue/dialog";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import Textarea from "primevue/textarea";
import Select from "primevue/select";
import Menu from "primevue/menu";
import ToggleSwitch from "primevue/toggleswitch";
import type { MenuItem } from "primevue/menuitem";
import { useToast } from "primevue/usetoast";
import ExportMenu from "./export/ExportMenu.vue";
import { headerMenuItems } from "./columns/headerMenu";
import { useColumnBindings } from "./columns/useColumnBindings";
import { copyMenuItems, filterMenuItems } from "./selection/rowMenuItems";
import { useRowFlash } from "./live/useRowFlash";
import {
  fetchPage,
  interpolate,
  runAction,
  watch as watchResource,
  type ResolveContext,
} from "@/api/dataSource";
import type {
  Action,
  ColumnFilter,
  Column as ColumnSpec,
  DataSource,
  Field,
  FieldType as FieldTypeValue,
  Page,
  PageRequest,
  ResourceEvent,
  ResourceIdentity,
  Row,
  SortKey,
  TablePanelConfig,
} from "@/types/projection";
import {
  ColumnEditor,
  ColumnType,
  FieldType,
  RowClickAction,
} from "@/types/projection";
import type { PanelProps } from "../core/types";
import { dialogRoot, inputClass } from "@/primevue/preset";
import { cn } from "@/utils/cn";
import { insertMutation, updateMutation, type RowMutation } from "./mutation";
import { deleteMutation } from "./mutation";
import RowDetailDialog, { type DetailItem } from "./RowDetailDialog.vue";
import JsonCellDialog from "./JsonCellDialog.vue";
import DeleteRowDialog from "./DeleteRowDialog.vue";
import PrivilegedSaveDialog from "../shared/PrivilegedSaveDialog.vue";
import {
  isSaveCancelled,
  usePrivilegedSave,
} from "../shared/usePrivilegedSave";
import ActionOutputDialog from "./ActionOutputDialog.vue";
import ValueViewerDrawer from "./ValueViewerDrawer.vue";
import {
  cellValueEquals,
  coerceCellValue,
  fullCellText,
  isCellEditable,
  isInlineEditor,
  isJsonEditor,
  isStructuredValue,
  jsonEditorText,
  stableStringify,
  writableColumns,
} from "./cellEditing";
import BoolValue from "../shared/BoolValue.vue";
import { boolValue } from "../specialized/objectDetailFormat";
import { isSqlNull } from "./cellDisplay";
import {
  cellCopyText,
  cellFullText,
  cellText,
  iconCell,
  isNumericColumn,
} from "./cells/cellFormat";
import { envelopeKey, useTableColumns } from "./columns/useTableColumns";
import {
  useColumnLayout,
  type ColumnLayoutState,
} from "./columns/useColumnLayout";
import { MIN_COLUMN_PX } from "./columns/columnSizing";
import LastBulkResultButton from "../shared/LastBulkResultButton.vue";
import ColumnChooser from "./columns/ColumnChooser.vue";
import ColumnHeader from "./columns/ColumnHeader.vue";
import ColumnResizeHandle from "./columns/ColumnResizeHandle.vue";
import ColumnFilterPopover from "./filters/ColumnFilterPopover.vue";
import { describeFilter, valueFilter } from "./filters/filterOps";
import { toSQLInsert, toTSV } from "./selection/copyFormats";
import { useGridKeyboard, type CellRange } from "./selection/useGridKeyboard";
import { useStagedEdits } from "./editing/useStagedEdits";
import { PAGE_SIZES } from "@/stores/preferences";
import { ROW_HEIGHT, useTablePreferences } from "./tablePreferences";
import { writeClipboardText } from "../streaming/terminal/clipboardWrite";
import { useNavigableKinds } from "../core/navigable";
import { useWorkspaceStore } from "@/stores/workspace";
import { useDockStore } from "@/stores/dock";
import SkeletonList from "@/components/SkeletonList.vue";
import ActionBar from "../shared/ActionBar.vue";
import StatusBadge from "../shared/StatusBadge.vue";
import ResourceContextMenu from "../shared/ResourceContextMenu.vue";
import { useResourceContextMenu } from "../shared/useResourceContextMenu";
import { badgeClassFor } from "../shared/severity";
import PanelError from "../shared/PanelError.vue";
import FormField from "../form/FormField.vue";
import AppIcon from "@/components/AppIcon.vue";
import { useDirtyGuard } from "../shared/useDirtyGuard";
import { useCloseGuard } from "@/panels/core/closeGuard";
import { useConnectionInvalidationRefresh } from "../shared/useConnectionInvalidationRefresh";
import { useAnnouncer } from "./selection/useAnnouncer";

const props = defineProps<PanelProps>();
const emit = defineEmits<{
  select: [row: Row];
  actionDone: [action: Action, result?: Record<string, unknown>];
}>();

const toast = useToast();
const announcer = useAnnouncer();
function countOf(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? "" : "s"}`;
}
const workspace = useWorkspaceStore();
const { density, defaultPageSize, toggleDensity } = useTablePreferences();

// The grid's own row identity lives in the NUL-prefixed envelope space, so it
// never shadows a user column.
const RID = "\u0000rid";
let ridSeq = 0;

// Row identity must survive a refetch: PrimeVue keys every <tr> (and its editing
// meta) on it, so a fresh sequence number per fetch would remount the whole grid.
function rowIdentity(row: Row): string | undefined {
  const ref = rowRef(row);
  if (ref?.uid) return ref.uid;
  const id = (row as Record<string, unknown>)._id;
  if (id != null && id !== "") return stableStringify(id);
  const key = rowKey(row);
  if (key && Object.keys(key).length) return stableStringify(key);
  const cols = tableConfig.value?.rowKey;
  if (cols?.length && cols.every((c) => row[c] != null))
    return stableStringify(Object.fromEntries(cols.map((c) => [c, row[c]])));
  return undefined;
}

function assignRid(row: Row): void {
  const r = row as Record<string, unknown>;
  if (r[RID]) return;
  const identity = rowIdentity(row);
  r[RID] = identity ? `k:${identity}` : String(++ridSeq);
}
function rid(row: Row): string {
  return ((row as Record<string, unknown>)[RID] as string) ?? "";
}

const rows = ref<Row[]>([]);
const total = ref<number | undefined>();
const hasMore = ref(false);
const loading = ref(false);
const refreshing = ref(false);
const editingRid = ref<string | null>(null);
let loadSeq = 0;
const error = ref<string | null>(null);
const filterText = ref("");
const sort = ref<SortKey[]>([]);
const where = ref<ColumnFilter[]>([]);
const first = ref(0);
const pageSizeOptions = [...PAGE_SIZES];
const MAX_PAGE_SIZE = PAGE_SIZES[PAGE_SIZES.length - 1];
const pageSizeOverride = ref<number | undefined>();
const pageSize = computed(() =>
  Math.min(pageSizeOverride.value ?? defaultPageSize.value, MAX_PAGE_SIZE),
);
const columnState = shallowRef<ColumnLayoutState>({});
const cursorsByFirst = reactive(new Map<number, string>());
const selection = ref<Row[]>([]);
const actionOutput = ref<{
  title: string;
  output: string;
  truncated: boolean;
} | null>(null);
const deleteTarget = ref<Row | null>(null);
const deleteBusy = ref(false);
const deleteError = ref<string | null>(null);

const tableConfig = computed(
  () => props.config as TablePanelConfig | undefined,
);
const resolveContext = (): ResolveContext => ({
  resource: props.resource,
  record: props.record,
});

const stateKey = computed(() =>
  [
    props.connectionId,
    props.source?.routeId ?? "",
    stableStringify(props.source?.params ?? {}),
    props.resource?.uid ?? "",
  ].join("|"),
);

function defaultSort(): SortKey[] {
  const ds = tableConfig.value?.defaultSort;
  return ds ? [{ field: ds.field, desc: ds.desc }] : [];
}

// Larger pages scroll virtually and stutter on wide rows; "Export all" covers
// reading more than a page at once.

function restoreTableState(): void {
  const state = workspace.tableState(stateKey.value, {
    filterText: "",
    sort: defaultSort(),
    where: [],
    first: 0,
  });
  filterText.value = state.filterText;
  sort.value = state.sort;
  where.value = state.where;
  first.value = state.first;
  pageSizeOverride.value = state.pageSize;
  columnState.value = state.columns ?? {};
}

function saveTableState(): void {
  if (!stateKey.value) return;
  workspace.setTableState(stateKey.value, {
    filterText: filterText.value,
    sort: sort.value,
    where: where.value,
    first: first.value,
    pageSize: pageSizeOverride.value,
    columns: columnState.value,
  });
}

function resetCursors(): void {
  cursorsByFirst.clear();
}

function cursorFor(targetFirst: number): string {
  if (targetFirst <= 0) return "";
  return cursorsByFirst.get(targetFirst) ?? String(targetFirst);
}

// The paginator advances by pageSize, so that offset must map to this cursor even
// when the source returned a short page; keep the item-count offset too for
// sources that page by however many rows they actually produced.
function rememberNextCursor(targetFirst: number, page: Page<Row>): void {
  if (!page.nextCursor) return;
  cursorsByFirst.set(targetFirst + pageSize.value, page.nextCursor);
  if (page.items.length)
    cursorsByFirst.set(targetFirst + page.items.length, page.nextCursor);
}

function pageRequest(targetFirst: number): PageRequest {
  return {
    cursor: cursorFor(targetFirst),
    limit: pageSize.value,
    filter: filterText.value ? { q: filterText.value } : undefined,
    sort: sort.value.length ? sort.value : undefined,
    where: where.value.length ? where.value : undefined,
  };
}

const watchSource = computed(() => tableConfig.value?.watch);
const globalActions = computed(() =>
  resolveActions(tableConfig.value?.actionIds ?? []),
);
const rowActions = computed(() =>
  resolveActions(tableConfig.value?.rowActionIds ?? []),
);
// The grid's own "Delete row" item covers an action on the same route.
const menuActions = computed(() => {
  const seen = new Set<string>();
  const builtInDelete = showDeleteColumn.value
    ? deleteSource.value?.routeId
    : undefined;
  return [
    ...rowActions.value,
    ...resolveActions(tableConfig.value?.menuActionIds ?? []),
  ].filter(
    (a) =>
      a.routeId !== builtInDelete && !seen.has(a.id) && Boolean(seen.add(a.id)),
  );
});
const emptyText = computed(() => tableConfig.value?.emptyText ?? "No rows.");
const note = computed(() => tableConfig.value?.note ?? "");

// --- columns -----------------------------------------------------------------

const {
  columns,
  loading: columnsLoading,
  primaryKeys,
  foreignKeys,
  load: loadDynamicColumns,
  reset: resetDynamicColumns,
  invalidate: invalidateColumns,
} = useTableColumns({
  connectionId: () => props.connectionId,
  config: () => tableConfig.value,
  rows,
  context: resolveContext,
});

const relativeNow = ref(Date.now());
const hasRelativeTimeColumn = computed(() =>
  columns.value.some((col) => col.type === ColumnType.RelativeTime),
);
function display(row: Row, col: ColumnSpec): string {
  return cellText(row, col, relativeNow.value);
}

const layout = useColumnLayout({
  columns,
  rows,
  render: (row, col) => cellText(row, col, Date.now()),
  state: () => columnState.value,
  save: (next) => {
    columnState.value = next;
    saveTableState();
  },
});
const visibleColumns = layout.visible;

const canExport = computed(() => Boolean(tableConfig.value?.exportable));
function exportPageFetch(
  cursor: string,
  limit: number,
  signal: AbortSignal,
): Promise<Page<Row>> {
  return fetchPage<Row>(
    props.connectionId,
    props.source!,
    resolveContext(),
    { ...pageRequest(0), cursor, limit },
    signal,
  );
}

// --- editing -----------------------------------------------------------------

const insertSource = computed(() => tableConfig.value?.insert);
const updateSource = computed(() => tableConfig.value?.update);
const deleteSource = computed(() => tableConfig.value?.delete);
const privilegedSave = usePrivilegedSave(props);
// Editing waits for the projection: until it is known, whether a write needs
// the typed name is not.
const editable = computed(
  () =>
    Boolean(tableConfig.value?.editable) &&
    privilegedSave.ready.value &&
    Boolean(insertSource.value || updateSource.value || deleteSource.value),
);
const editableCells = computed(() => editable.value && !!updateSource.value);
function canEditCell(col: ColumnSpec): boolean {
  return editableCells.value && isCellEditable(col);
}
function canInlineEditCell(col: ColumnSpec): boolean {
  return editableCells.value && isInlineEditor(col);
}
function canJsonEditCell(col: ColumnSpec): boolean {
  return editableCells.value && isJsonEditor(col);
}
const selectable = computed(
  () => rowActions.value.length > 0 || tableConfig.value?.selectable === true,
);
const addRowLoading = computed(
  () => columnsLoading.value || (loading.value && !columns.value.length),
);
const addRowTitle = computed(() =>
  columns.value.length ? "Add a row" : "No editable columns available",
);

const staged = computed(
  () => Boolean(tableConfig.value?.stagedEdits) && editable.value,
);

const stagedEdits = useStagedEdits({
  rows,
  rid,
  keyFor,
  insertValues: (row) => insertValues(row, { keepNull: true }),
  sources: () => ({
    insert: insertSource.value,
    update: updateSource.value,
    delete: deleteSource.value,
  }),
  mutate: (src, body, row) => mutate(src, body, row, true),
  confirm: (routeIds) => privilegedSave.confirmAny(routeIds, "Commit"),
  reload: () => load(first.value),
});
const {
  pendingCount,
  committing,
  isInserted,
  isDeleted,
  isEdited,
  stageCellEdit,
} = stagedEdits;

const { confirmBeforeDiscard } = useDirtyGuard({
  isDirty: () => pendingCount.value > 0,
  header: "Discard table changes?",
  message: "This table has unsaved changes. Discard them and continue?",
});
useCloseGuard(() =>
  pendingCount.value > 0 ? "The table has unsaved row changes." : null,
);

function onDeleteClick(row: Row): void {
  if (staged.value) stagedEdits.toggleDelete(row);
  else askDeleteRow(row);
}

function canDelete(row: Row): boolean {
  return (
    (Boolean(deleteSource.value) && !!keyFor(row)) ||
    (staged.value && isInserted(row))
  );
}

// A field left blank in the insert dialog must be omitted so the column default
// applies; only a materialised row the user explicitly set to NULL ships one.
function insertValues(
  row: Row,
  opts: { keepNull?: boolean } = {},
): Record<string, unknown> {
  const values: Record<string, unknown> = {};
  for (const col of writableColumns(columns.value)) {
    const v = row[col.key];
    if (v === "" || v === undefined) continue;
    if (v === null && !opts.keepNull) continue;
    values[col.key] = v;
  }
  return values;
}

// An incomplete key must be null, not a partially-filled object: JSON drops the
// undefined members and the server would see an unfiltered predicate.
function keyFor(row: Row): Record<string, unknown> | null {
  const explicit = rowKey(row);
  if (
    explicit &&
    typeof explicit === "object" &&
    Object.keys(explicit).length
  ) {
    return explicit as Record<string, unknown>;
  }
  const cols = tableConfig.value?.rowKey;
  if (cols?.length) {
    const key: Record<string, unknown> = {};
    for (const c of cols) {
      if (row[c] === undefined || row[c] === null) return null;
      key[c] = row[c];
    }
    return key;
  }
  return null;
}

// mutate writes one row change, first asking for the typed name when its route
// is privileged (unless the batch it belongs to already did).
async function mutate(
  src: DataSource,
  body: RowMutation,
  record?: Row | null,
  confirmed = false,
): Promise<void> {
  if (!confirmed) await privilegedSave.guard(src.routeId, mutationLabel(body));
  await runAction(
    props.connectionId,
    src.routeId,
    { resource: props.resource, record },
    body,
    src.params ?? {},
    src.method ?? "POST",
  );
}

function mutationLabel(body: RowMutation): string {
  if ("values" in body && !("key" in body)) return "Add";
  if (!("values" in body)) return "Delete";
  return "Save";
}

async function onCellEditComplete(
  e: DataTableCellEditCompleteEvent,
): Promise<void> {
  try {
    const src = updateSource.value;
    if (!src) return;
    const data = e.data as Row;
    const col = columns.value.find((c) => c.key === e.field);
    if (!col || !canInlineEditCell(col)) return;
    const value = coerceCellValue(col, e.value, e.newValue);
    await commitCellValue(data, col, e.value, value);
  } finally {
    editingRid.value = null;
    refocusCell();
  }
}

function onCellEditCancel(): void {
  editingRid.value = null;
  refocusCell();
}

function onCellEditInit(e: DataTableCellEditInitEvent): void {
  editingRid.value = rid(e.data as Row) || null;
}

async function commitCellValue(
  data: Row,
  col: ColumnSpec,
  prev: unknown,
  value: unknown,
): Promise<boolean> {
  const src = updateSource.value;
  if (!src) return false;
  const field = col.key;
  if (staged.value && isInserted(data)) {
    // Not persisted yet — the value ships with the insert at commit time.
    if (!cellValueEquals(value, prev)) data[field] = value;
    return true;
  }
  const key = keyFor(data);
  if (!key) {
    data[field] = prev;
    toast.add({
      severity: "warn",
      summary: "Read-only row",
      detail: "This row has no key, so it cannot be edited.",
      life: 5000,
    });
    return false;
  }
  if (cellValueEquals(value, prev)) return true;
  data[field] = value;
  if (staged.value) {
    stageCellEdit(data, field, prev);
    return true;
  }
  try {
    await mutate(src, updateMutation(key, { [field]: value }), data);
  } catch (err) {
    data[field] = prev;
    if (isSaveCancelled(err)) return false;
    toast.add({
      severity: "error",
      summary: "Update failed",
      detail: (err as Error).message,
      life: 6000,
    });
    return false;
  }
  // Editing a key column invalidates the row's key envelope: refetch so the next
  // edit on that row does not target the old key.
  if (field in key) await load(first.value);
  return true;
}

// A privileged delete skips the plain dialog: the typed confirmation asks.
const privilegedDelete = computed(() =>
  privilegedSave.privileged(deleteSource.value?.routeId ?? ""),
);

function askDeleteRow(row: Row): void {
  if (!deleteSource.value || !keyFor(row)) return;
  deleteTarget.value = row;
  deleteError.value = null;
  if (privilegedDelete.value) void confirmDeleteRow();
}

function closeDeleteDialog(): void {
  if (deleteBusy.value) return;
  deleteTarget.value = null;
  deleteError.value = null;
}

const deleteRowLabel = computed(() => {
  const row = deleteTarget.value;
  if (!row) return "";
  const raw = row.label ?? row.name ?? row.id ?? rowKey(row);
  if (raw == null) return "";
  if (typeof raw === "string" || typeof raw === "number") return String(raw);
  return "";
});

async function confirmDeleteRow(): Promise<void> {
  const src = deleteSource.value;
  const row = deleteTarget.value;
  const key = row ? keyFor(row) : null;
  if (!src || !key) {
    closeDeleteDialog();
    return;
  }
  deleteBusy.value = true;
  deleteError.value = null;
  try {
    await mutate(src, deleteMutation(key), row);
    toast.add({ severity: "success", summary: "Row deleted", life: 3000 });
    deleteTarget.value = null;
    await load(first.value);
  } catch (err) {
    if (isSaveCancelled(err)) {
      if (privilegedDelete.value) deleteTarget.value = null;
      return;
    }
    if (privilegedDelete.value) deleteTarget.value = null;
    deleteError.value = (err as Error).message;
    toast.add({
      severity: "error",
      summary: "Delete failed",
      detail: (err as Error).message,
      life: 6000,
    });
  } finally {
    deleteBusy.value = false;
  }
}

const showInsert = ref(false);
const insertDraft = ref<Record<string, unknown>>({});
const inserting = ref(false);

const COLUMN_FIELD_TYPE: Partial<
  Record<NonNullable<ColumnSpec["editor"]>, FieldTypeValue>
> = {
  [ColumnEditor.Text]: FieldType.Text,
  [ColumnEditor.Textarea]: FieldType.Textarea,
  [ColumnEditor.Number]: FieldType.Decimal,
  [ColumnEditor.Toggle]: FieldType.Toggle,
  [ColumnEditor.Select]: FieldType.Select,
  [ColumnEditor.Json]: FieldType.Json,
};
const insertFields = computed<Field[]>(() =>
  writableColumns(columns.value).map((col) => ({
    key: col.key,
    label: col.label,
    type: COLUMN_FIELD_TYPE[col.editor ?? ColumnEditor.Text] ?? FieldType.Text,
    options: col.options,
    placeholder: col.nullable ? "NULL" : undefined,
  })),
);

const insertErrors = ref<Record<string, string>>({});

function openInsert(): void {
  insertDraft.value = {};
  insertErrors.value = {};
  showInsert.value = true;
}

function setInsertValue(key: string, value: unknown): void {
  insertDraft.value[key] = value;
  if (insertErrors.value[key]) {
    const rest = { ...insertErrors.value };
    delete rest[key];
    insertErrors.value = rest;
  }
}

function validateInsert(): boolean {
  const errors: Record<string, string> = {};
  for (const f of insertFields.value) {
    if (f.type !== FieldType.Decimal) continue;
    const msg = numericError(insertDraft.value[f.key]);
    if (msg) errors[f.key] = msg;
  }
  insertErrors.value = errors;
  return Object.keys(errors).length === 0;
}

// Number fields hold the typed text; it is sent as a JS number only when that
// number is exact, so bigint and numeric values reach the server unrounded.
function exactInsertDraft(): Row {
  const out: Row = { ...insertDraft.value };
  for (const f of insertFields.value) {
    const v = out[f.key];
    if (f.type === FieldType.Decimal && typeof v === "string" && v !== "")
      out[f.key] = exactNumber(v);
  }
  return out;
}

async function submitInsert(): Promise<void> {
  const src = insertSource.value;
  if (!src) return;
  if (!validateInsert()) return;
  const values = insertValues(exactInsertDraft());
  if (staged.value) {
    const row = { ...values } as Row;
    assignRid(row);
    stagedEdits.stageInsert(row);
    showInsert.value = false;
    return;
  }
  inserting.value = true;
  try {
    await mutate(src, insertMutation(values), values as Row);
    showInsert.value = false;
    toast.add({ severity: "success", summary: "Row added", life: 3000 });
    await load(0);
  } catch (err) {
    if (isSaveCancelled(err)) return;
    toast.add({
      severity: "error",
      summary: "Insert failed",
      detail: (err as Error).message,
      life: 6000,
    });
  } finally {
    inserting.value = false;
  }
}

function linkRef(row: Row, col: ColumnSpec): ResourceIdentity | null {
  const ref = rowLinks(row)?.[col.key];
  return ref && row[col.key] != null && row[col.key] !== "" ? ref : null;
}
function openLink(ref: ResourceIdentity): void {
  emit("select", withRowRef({}, ref));
}

const jsonEdit = ref<{
  row: Row;
  col: ColumnSpec;
  text: string;
  error: string | null;
  saving: boolean;
} | null>(null);

function openJsonEdit(row: Row, col: ColumnSpec): void {
  jsonEdit.value = {
    row,
    col,
    text: jsonEditorText(row[col.key]),
    error: null,
    saving: false,
  };
}

function closeJsonEdit(): void {
  if (jsonEdit.value?.saving) return;
  jsonEdit.value = null;
}

function updateJsonEditText(value: string): void {
  if (jsonEdit.value) jsonEdit.value.text = value;
}

async function saveJsonEdit(): Promise<void> {
  const edit = jsonEdit.value;
  if (!edit) return;
  let value: unknown;
  const raw = edit.text.trim();
  if (!raw && edit.col.nullable) value = null;
  else {
    try {
      value = JSON.parse(raw);
    } catch (err) {
      edit.error = (err as Error).message;
      return;
    }
  }
  const prev = edit.row[edit.col.key];
  edit.saving = true;
  edit.error = null;
  const ok = await commitCellValue(edit.row, edit.col, prev, value);
  edit.saving = false;
  if (ok) jsonEdit.value = null;
}

// --- cell presentation -------------------------------------------------------

function badgeClass(row: Row, col: ColumnSpec): string {
  return badgeClassFor(col.severities, row[col.key]);
}

const numericKeys = computed(
  () => new Set(columns.value.filter(isNumericColumn).map((c) => c.key)),
);

// Built once per column: cellClass runs for every rendered cell.
const baseCellClass = computed(() => {
  const out = new Map<string, string>();
  for (const col of columns.value) {
    out.set(
      col.key,
      col.type === ColumnType.Icon
        ? "flex h-5 min-w-0 items-center justify-center"
        : cn(
            "group/cell relative flex h-5 min-w-0 items-center gap-1",
            numericKeys.value.has(col.key) && "justify-end tabular-nums",
            canEditCell(col) &&
              "-mx-1.5 rounded px-1.5 transition-colors hover:bg-primary-50 focus-within:bg-primary-50 dark:hover:bg-primary-500/10 dark:focus-within:bg-primary-500/10",
          ),
    );
  }
  return out;
});
const EDITED_CELL =
  " bg-amber-100 font-medium text-amber-900 dark:bg-amber-500/20 dark:text-amber-100";
const NULL_CELL = " text-xs text-muted-color italic dark:text-surface-400";

function cellClass(row: Row, col: ColumnSpec): string {
  const base = baseCellClass.value.get(col.key) ?? "";
  if (col.type === ColumnType.Icon) return base;
  if (staged.value && isEdited(row, col.key)) return base + EDITED_CELL;
  const v = row[col.key];
  if (isSqlNull(col, v) || v === null) return base + NULL_CELL;
  return base;
}

const colByKey = computed(
  () => new Map(columns.value.map((c) => [c.key, c] as const)),
);
const rowByRid = computed(() => new Map(rows.value.map((r) => [rid(r), r])));

// One delegated listener titles a cell only while its text is cut off, so the
// grid carries no per-cell tooltip state and hovering costs one lookup.
function onCellHover(e: MouseEvent): void {
  const el = (e.target as HTMLElement | null)?.closest?.<HTMLElement>(
    '[data-test="table-cell-value"]',
  );
  if (!el) return;
  const td = el.closest<HTMLElement>("td[data-col]");
  const rowEl = el.closest<HTMLElement>("tr[data-rid]");
  const col = td && colByKey.value.get(td.dataset.col ?? "");
  const row = rowEl && rowByRid.value.get(rowEl.dataset.rid ?? "");
  if (!col || !row) return;
  const text = el.querySelector<HTMLElement>("[data-cell-text]") ?? el;
  const full = cellFullText(row, col, relativeNow.value);
  const cut = text.scrollWidth > text.clientWidth + 1;
  if (cut || full !== text.textContent?.trim()) el.title = full;
  else el.removeAttribute("title");
}

// --- layout & density --------------------------------------------------------

// Row buttons stay within the compact row height so virtual scrolling can
// rely on a fixed row size.
const ROW_ICON_BUTTON =
  "inline-flex h-5 w-5 items-center justify-center rounded text-surface-500 outline-none transition-colors hover:bg-surface-200 hover:text-surface-900 focus-visible:ring-2 focus-visible:ring-primary-500/50 dark:text-surface-400 dark:hover:bg-surface-700 dark:hover:text-surface-50";
const showMenuColumn = computed(() => rows.value.length > 0);
const showDeleteColumn = computed(
  () => editable.value && Boolean(deleteSource.value || staged.value),
);
const detailEnabled = computed(
  () => tableConfig.value?.rowClick === RowClickAction.Detail,
);
const showDetailColumn = computed(
  () => detailEnabled.value && !editableCells.value,
);
const bindings = useColumnBindings({
  columns: visibleColumns,
  pinnedKeys: layout.pinnedKeys,
  widthVar: layout.widthVar,
  selectable,
  showDelete: showDeleteColumn,
  showDetail: showDetailColumn,
  showMenu: showMenuColumn,
});
const {
  pinnedSet,
  selectBinding,
  deleteBinding,
  detailBinding,
  menuBinding,
  columnBindings,
} = bindings;
const tableStyle = computed(() => ({
  tableLayout: "fixed",
  width: `calc(var(--grid-cols-w) + ${bindings.extraWidth.value}px)`,
  minWidth: "100%",
}));
const DENSITY_VARS = {
  comfortable: {
    "--grid-py": "0.5rem",
    "--grid-px": "0.875rem",
    "--grid-head-py": "0.5rem",
  },
  compact: {
    "--grid-py": "2px",
    "--grid-px": "0.625rem",
    "--grid-head-py": "0.3125rem",
  },
};
const gridStyle = computed(() => ({
  ...layout.cssVars.value,
  ...DENSITY_VARS[density.value],
}));

// Every visible cell re-renders when the virtual range moves, so pages up to
// 250 rows render in full (smoother to scroll) and larger ones are virtual.
const VIRTUAL_THRESHOLD = 250;
const virtual = computed(() => rows.value.length > VIRTUAL_THRESHOLD);
const rowHeight = computed(() => ROW_HEIGHT[density.value]);
const virtualOptions = computed(() =>
  virtual.value
    ? { itemSize: rowHeight.value, numToleratedItems: 30 }
    : undefined,
);

const gridRoot = useTemplateRef<HTMLElement>("gridRoot");
const dataTable = useTemplateRef<InstanceType<typeof DataTable>>("dataTable");
const scrollLeft = ref(false);
const scrollRight = ref(false);

function scrollElement(): HTMLElement | null {
  const root = gridRoot.value;
  return (
    root?.querySelector<HTMLElement>('[data-pc-name="virtualscroller"]') ??
    root?.querySelector<HTMLElement>('[data-pc-section="tablecontainer"]') ??
    null
  );
}
function measureScroll(): void {
  const el = scrollElement();
  if (!el) {
    scrollLeft.value = scrollRight.value = false;
    return;
  }
  scrollLeft.value = el.scrollLeft > 1;
  scrollRight.value = el.scrollLeft + el.clientWidth < el.scrollWidth - 1;
}
let scrollFrame = 0;
function onGridScroll(): void {
  if (scrollFrame) return;
  scrollFrame = requestAnimationFrame(() => {
    scrollFrame = 0;
    measureScroll();
  });
}
useResizeObserver(gridRoot, onGridScroll);
vueWatch([layout.cssVars, () => rows.value.length], () =>
  nextTick(onGridScroll),
);

function scrollByPage(dir: 1 | -1): void {
  const el = scrollElement();
  el?.scrollBy({ left: dir * el.clientWidth * 0.8, behavior: "smooth" });
}

// --- sort & filters ----------------------------------------------------------

const multiSortMeta = computed<DataTableSortMeta[]>(() =>
  sort.value.map((s) => ({ field: s.field, order: s.desc ? -1 : 1 })),
);

function applyQueryChange(change: () => void): void {
  void confirmRowReplacement(async () => {
    change();
    first.value = 0;
    resetCursors();
    saveTableState();
    await load(0);
  });
}

function onSort(e: DataTableSortEvent): void {
  const meta =
    e.multiSortMeta ??
    (e.sortField ? [{ field: e.sortField, order: e.sortOrder }] : []);
  applyQueryChange(() => {
    sort.value = meta
      .filter((m) => m.field && m.order)
      .map((m) => ({ field: String(m.field), desc: m.order === -1 }));
  });
}

function setSort(field: string, dir: "asc" | "desc" | null): void {
  applyQueryChange(() => {
    sort.value =
      dir === null
        ? sort.value.filter((s) => s.field !== field)
        : [{ field, desc: dir === "desc" }];
  });
}

function sortOf(field: string): SortKey | undefined {
  return sort.value.find((s) => s.field === field);
}

const filterByField = computed(
  () => new Map(where.value.map((f) => [f.field, f])),
);
const filterPopover =
  useTemplateRef<InstanceType<typeof ColumnFilterPopover>>("filterPopover");

function openFilter(event: Event, col: ColumnSpec, anchor?: HTMLElement): void {
  filterPopover.value?.open(
    event,
    col,
    filterByField.value.get(col.key),
    anchor,
  );
}

function applyFilter(filter: ColumnFilter): void {
  applyQueryChange(() => {
    where.value = [
      ...where.value.filter((f) => f.field !== filter.field),
      filter,
    ];
  });
}

function clearFilter(field: string): void {
  if (!filterByField.value.has(field)) return;
  applyQueryChange(() => {
    where.value = where.value.filter((f) => f.field !== field);
  });
}

function clearAllFilters(): void {
  applyQueryChange(() => {
    where.value = [];
  });
}

function columnLabel(field: string): string {
  return colByKey.value.get(field)?.label ?? field;
}

// --- column header menu ------------------------------------------------------

const headerMenu = useTemplateRef<InstanceType<typeof Menu>>("headerMenu");
const headerTarget = shallowRef<{
  col: ColumnSpec;
  anchor: HTMLElement;
} | null>(null);

function openHeaderMenu(event: Event, col: ColumnSpec): void {
  const anchor =
    (event.currentTarget as HTMLElement | null)?.closest<HTMLElement>("th") ??
    (event.currentTarget as HTMLElement);
  headerTarget.value = { col, anchor };
  headerMenu.value?.toggle(event);
}

const headerItems = computed<MenuItem[]>(() => {
  const t = headerTarget.value;
  if (!t) return [];
  return headerMenuItems(t.col, t.anchor, {
    sortOf,
    setSort,
    filtered: (key) => filterByField.value.has(key),
    openFilter,
    visibleKeys: visibleColumns.value.map((c) => c.key),
    layout,
  });
});

// --- loading -----------------------------------------------------------------

function blockPendingRowReplacement(): boolean {
  if (pendingCount.value === 0) return false;
  toast.add({
    severity: "warn",
    summary: "Unsaved changes",
    detail: "Commit or discard table changes before replacing these rows.",
    life: 5000,
  });
  return true;
}

async function confirmRowReplacement(
  action: () => void | Promise<void>,
): Promise<boolean> {
  return confirmBeforeDiscard(async () => {
    stagedEdits.discard();
    await action();
  });
}

async function load(targetFirst = first.value): Promise<void> {
  if (!props.source) return;
  if (blockPendingRowReplacement()) return;
  loading.value = true;
  error.value = null;
  selection.value = [];
  stagedEdits.clear();
  const seq = ++loadSeq;
  try {
    await loadDynamicColumns();
    const page = await fetchPage<Row>(
      props.connectionId,
      props.source,
      resolveContext(),
      pageRequest(targetFirst),
    );
    if (seq !== loadSeq) return;
    page.items.forEach(assignRid);
    rememberNextCursor(targetFirst, page);
    rows.value = page.items;
    hasMore.value = Boolean(page.nextCursor);
    total.value = page.total;
    first.value = targetFirst;
    announcer.announce(
      page.total === undefined
        ? `${countOf(page.items.length, "row")} shown`
        : countOf(page.total, "row"),
    );
  } catch (e) {
    if (seq === loadSeq) error.value = (e as Error).message;
  } finally {
    if (seq === loadSeq) loading.value = false;
  }
}

// An explicit refresh re-reads the schema; paging and sorting keep the cache.
async function guardedLoad(targetFirst = first.value): Promise<void> {
  await confirmRowReplacement(async () => {
    invalidateColumns();
    await load(targetFirst);
  });
}

function onPage(e: DataTablePageEvent): void {
  void confirmRowReplacement(async () => {
    if (e.rows !== pageSize.value) resetCursors();
    first.value = e.first;
    pageSizeOverride.value = e.rows;
    saveTableState();
    await load(e.first);
  });
}

const totalRecords = computed(
  () =>
    total.value ??
    first.value + rows.value.length + (hasMore.value ? pageSize.value : 0),
);
// The table is an interactive grid: one roving cell focus, cells selectable.
// An unknown total reports -1, as WAI-ARIA asks.
const gridProps = computed(() => ({
  role: "grid",
  "aria-multiselectable": true,
  "aria-rowcount": total.value === undefined ? -1 : total.value + 1,
  "aria-colcount": bindings.colCount.value,
}));

const pageReport = computed(() =>
  total.value == null ? "{first}–{last}" : "{first}–{last} of {totalRecords}",
);

// --- row activation ----------------------------------------------------------

function isInteractiveTarget(target: EventTarget | null): boolean {
  return (
    target instanceof Element &&
    Boolean(
      target.closest(
        'button,a,input,select,textarea,[role="button"],[role="checkbox"],[role="separator"]',
      ),
    )
  );
}

const navigableKinds = useNavigableKinds();
const rowClickMode = computed(() => tableConfig.value?.rowClick);
const detailRow = ref<Row | null>(null);

function navigates(row: Row): boolean {
  const ref = rowRef(row);
  return Boolean(ref && navigableKinds.value.has(ref.kind));
}

function toggleSelection(row: Row): void {
  selection.value =
    selection.value.length === 1 && rid(selection.value[0]) === rid(row)
      ? []
      : [row];
}

function toggleInSelection(row: Row): void {
  const id = rid(row);
  selection.value = selection.value.some((r) => rid(r) === id)
    ? selection.value.filter((r) => rid(r) !== id)
    : [...selection.value, row];
}

function onRowClick(e: DataTableRowClickEvent): void {
  const row = e.data as Row;
  const target = e.originalEvent?.target ?? null;
  if (isInteractiveTarget(target)) return;
  if (
    selectable.value &&
    target instanceof Element &&
    target.closest('[data-p-selection-column="true"]')
  ) {
    toggleInSelection(row);
    return;
  }
  if (editableCells.value) return; // body reserved for cell editing
  if ((e.originalEvent as MouseEvent | undefined)?.shiftKey) return;
  activateRow(row);
}

function activateRow(row: Row): void {
  switch (rowClickMode.value) {
    case RowClickAction.None:
      return;
    case RowClickAction.Detail:
      detailRow.value = row;
      return;
    case RowClickAction.Select:
      toggleSelection(row);
      return;
    case RowClickAction.Navigate:
      if (rowRef(row)) emit("select", row);
      return;
  }
  if (navigates(row) || (rowRef(row) && !selectable.value)) emit("select", row);
  else if (selectable.value) toggleSelection(row);
}

function rowClickable(row: Row): boolean {
  if (editableCells.value) return false;
  const mode = rowClickMode.value;
  if (mode) return mode !== RowClickAction.None;
  return navigates(row) || Boolean(rowRef(row)) || selectable.value;
}

const flash = useRowFlash((row) => {
  const id = rid(row);
  return id.startsWith("k:") ? id : null;
});

function rowClass(row: Row): string {
  if (staged.value && isDeleted(row)) return "line-through opacity-50";
  if (staged.value && isInserted(row))
    return "bg-emerald-50 dark:bg-emerald-500/10";
  const cursor = rowClickable(row) ? "cursor-pointer" : "cursor-default";
  // Live updates tint changed rows, then fade back.
  return flash.isFlashing(row)
    ? `${cursor} bg-amber-50 dark:bg-amber-500/10`
    : `${cursor} motion-safe:transition-colors motion-safe:duration-1000`;
}

// aria-rowindex is the row's place in the whole result (the header row is 1),
// so a virtual or paged window still reports "row 512 of 100000".
const rowPT = new WeakMap<Row, Record<string, unknown>>();
function bodyRowPT(options: {
  context?: { index?: number };
}): Record<string, unknown> {
  const index = options?.context?.index ?? -1;
  const row = rows.value[index];
  if (!row) return {};
  const rowIndex = first.value + index + 2;
  const cached = rowPT.get(row);
  if (cached?.["aria-rowindex"] === rowIndex) return cached;
  const pt: Record<string, unknown> = {
    "data-rid": rid(row),
    "aria-rowindex": rowIndex,
  };
  rowPT.set(row, pt);
  return pt;
}
const TABLE_PT = { bodyRow: bodyRowPT, headerRow: { "aria-rowindex": 1 } };
const MERGE_PT = { mergeProps: true };

function humanize(key: string): string {
  const spaced = key
    .replace(/[_-]+/g, " ")
    .replace(/([a-z\d])([A-Z])/g, "$1 $2");
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

const detailItems = computed<DetailItem[]>(() => {
  const r = detailRow.value;
  if (!r) return [];
  const items: DetailItem[] = [];
  const declared = new Set<string>();
  for (const col of columns.value) {
    declared.add(col.key);
    items.push({
      key: col.key,
      label: col.label,
      text: isStructuredValue(r[col.key])
        ? fullCellText(r[col.key])
        : display(r, col),
      badge: col.type === ColumnType.Badge ? badgeClass(r, col) : undefined,
    });
  }
  const hidden = new Set(tableConfig.value?.hiddenColumns ?? []);
  for (const key of Object.keys(r)) {
    if (declared.has(key) || hidden.has(key) || envelopeKey(r, key)) continue;
    const v = (r as Record<string, unknown>)[key];
    if (v === undefined || v === null || v === "") continue;
    items.push({
      key,
      label: humanize(key),
      text: isStructuredValue(v) ? fullCellText(v) : String(v),
    });
  }
  return items;
});

function rowTitle(r: Row): string {
  const raw =
    r.label ?? r.name ?? rowRef(r)?.name ?? r[columns.value[0]?.key ?? ""];
  return raw != null && raw !== "" && typeof raw !== "object"
    ? String(raw)
    : "Details";
}
const detailTitle = computed(() =>
  detailRow.value ? rowTitle(detailRow.value) : "",
);

function resolveActions(ids: string[]): Action[] {
  return ids
    .map((id) => props.actions?.find((a) => a.id === id))
    .filter((a): a is Action => Boolean(a));
}

async function onActionDone(
  action: Action,
  result?: Record<string, unknown>,
): Promise<void> {
  if (typeof result?.output === "string" && !action.onSuccess?.selectTab) {
    actionOutput.value = {
      title: action.label,
      output: result.output,
      truncated: result.truncated === true,
    };
  }
  await guardedLoad(first.value);
  emit("actionDone", action, result);
}

// --- value viewer ------------------------------------------------------------

const viewer = shallowRef<{
  title: string;
  subtitle?: string;
  value: unknown;
  text: string;
} | null>(null);

function viewCell(row: Row, col: ColumnSpec): void {
  viewer.value = {
    title: col.label,
    subtitle: rowTitle(row),
    value: row[col.key],
    text: cellFullText(row, col, relativeNow.value),
  };
}

function rowData(row: Row): Record<string, unknown> {
  return Object.fromEntries(
    Object.entries(row).filter(([k]) => !envelopeKey(row, k)),
  );
}

function viewRow(row: Row): void {
  viewer.value = {
    title: rowTitle(row),
    subtitle: "Row",
    value: rowData(row),
    text: "",
  };
}

// --- clipboard ---------------------------------------------------------------

async function copy(text: string, what: string): Promise<void> {
  const ok = await writeClipboardText(text);
  announcer.announce(ok ? `Copied ${what}` : "Copy failed");
  toast.add({
    severity: ok ? "success" : "error",
    summary: ok ? `Copied ${what}` : "Copy failed",
    detail: ok ? undefined : "The browser blocked clipboard access.",
    life: ok ? 2000 : 5000,
  });
}

const sqlCopy = computed(() => tableConfig.value?.sqlCopy);
function insertText(targets: Row[]): string {
  const cfg = sqlCopy.value;
  if (!cfg) return "";
  const ctx = resolveContext();
  return toSQLInsert(
    cfg.table.map((t) => interpolate(t, ctx)),
    cfg.quote,
    layout.ordered.value,
    targets,
  );
}

function rangeText(range: CellRange): string {
  if (range.rows.length === 1 && range.cols.length === 1)
    return cellCopyText(range.rows[0][range.cols[0].key]);
  return toTSV(
    range.cols.map((c) => c.key),
    range.rows,
  );
}

// --- keyboard ----------------------------------------------------------------

const keyboard = useGridKeyboard({
  root: () => gridRoot.value,
  rows,
  columns: visibleColumns,
  rid,
  onActivate: (row, col, cell) => {
    if (canJsonEditCell(col)) openJsonEdit(row, col);
    else if (canInlineEditCell(col)) startCellEdit(cell);
    else if (rowClickable(row)) activateRow(row);
    else viewCell(row, col);
  },
  onToggleSelect: (row) => {
    if (selectable.value) toggleInSelection(row);
  },
  onMenu: (cell, row, col) => {
    prepareMenu(row, col);
    menuFromKeyboard = true;
    void nextTick(() => contextMenu.value?.openAt(cell));
  },
  copyText: rangeText,
  onCopied: (range) => {
    const summary =
      range.rows.length * range.cols.length === 1
        ? "Copied value"
        : `Copied ${range.rows.length}×${range.cols.length} cells`;
    announcer.announce(summary);
    toast.add({ severity: "success", summary, life: 1500 });
  },
  onRangeChange: (r, c) =>
    announcer.announce(
      `${countOf(r, "row")} by ${countOf(c, "column")} selected`,
    ),
  scrollToRow: (index) => {
    const dt = dataTable.value as unknown as {
      getVirtualScrollerRef?: () => {
        scrollToIndex?: (i: number, behavior?: ScrollBehavior) => void;
      } | null;
    } | null;
    dt?.getVirtualScrollerRef?.()?.scrollToIndex?.(index, "smooth");
  },
});

function refocusCell(): void {
  const f = keyboard.focused.value;
  if (f) void nextTick(() => keyboard.focusCell(f));
}

// As in every SQL client, a click selects a cell and a double-click, Enter or
// F2 edits it. The DataTable opens its editor on any cell click, so plain
// clicks stop here and only an explicit edit gets through.
let editClick = false;
function startCellEdit(cell: HTMLElement): void {
  editClick = true;
  cell.click();
  editClick = false;
}
function onGridClickCapture(e: MouseEvent): void {
  if (!editableCells.value || editClick) return;
  const target = e.target as HTMLElement | null;
  const cell = target?.closest<HTMLElement>("td[data-col]");
  if (!cell || cell.getAttribute("data-p-cell-editing") === "true") return;
  if (isInteractiveTarget(target)) return;
  // An open editor completes on the document click, which must not be cut off.
  if (gridRoot.value?.querySelector('td[data-p-cell-editing="true"]')) return;
  e.stopPropagation();
  cell.focus();
}
function onGridDblClick(e: MouseEvent): void {
  const cell = (e.target as HTMLElement | null)?.closest<HTMLElement>(
    "td[data-col]",
  );
  const col = cell && colByKey.value.get(cell.dataset.col ?? "");
  if (!cell || !col || !canInlineEditCell(col)) return;
  if (cell.getAttribute("data-p-cell-editing") === "true") return;
  startCellEdit(cell);
}

// --- row menu ----------------------------------------------------------------

const rowMenu = useResourceContextMenu({
  connectionId: () => props.connectionId,
  scope: () => props.source?.params,
  panel: () => props.resource,
  onDone: (action, result) => void onActionDone(action, result),
  actions: () => menuActions.value,
});
const contextMenu =
  useTemplateRef<InstanceType<typeof ResourceContextMenu>>("contextMenu");
const menuTarget = shallowRef<{
  row: Row;
  col: ColumnSpec | null;
  rows: Row[];
} | null>(null);
const contextMenuSelection = ref<Row | null>(null);

// Acting on a row inside the checked selection acts on the whole selection,
// as in every file manager; outside it, only on that row.
function prepareMenu(row: Row, col: ColumnSpec | null): void {
  menuFromKeyboard = false;
  const inSelection = selection.value.some((r) => rid(r) === rid(row));
  menuTarget.value = {
    row,
    col,
    rows: inSelection && selection.value.length > 1 ? selection.value : [row],
  };
  contextMenuSelection.value = row;
}

function onRowContextMenu(e: DataTableRowContextMenuEvent): void {
  const target = e.originalEvent.target as HTMLElement | null;
  if (target?.closest("input,textarea,[contenteditable=true]")) return;
  const key = target?.closest<HTMLElement>("td[data-col]")?.dataset.col;
  prepareMenu(e.data as Row, (key && colByKey.value.get(key)) || null);
  contextMenu.value?.showAt(e.originalEvent);
}

function onRowMenuButton(event: Event, row: Row): void {
  prepareMenu(row, null);
  contextMenu.value?.toggleAt(event);
}

// A menu opened from the keyboard hands focus back to its cell when it closes
// without moving focus anywhere else (Escape, or an item that opens nothing).
let menuFromKeyboard = false;
function onMenuHide(): void {
  contextMenuSelection.value = null;
  if (!menuFromKeyboard) return;
  menuFromKeyboard = false;
  const active = document.activeElement;
  if (
    !active ||
    active === document.body ||
    active.closest('[data-pc-name="tieredmenu"], [data-pc-name="contextmenu"]')
  )
    refocusCell();
}

const menuModel = computed<MenuItem[]>(() => {
  const t = menuTarget.value;
  if (!t) return [];
  const { row, col, rows: targets } = t;
  const n = targets.length;
  const copyItems = copyMenuItems({
    row,
    col,
    targets,
    keys: visibleColumns.value.map((c) => c.key),
    copy: (text, what) => void copy(text, what),
    insertText: sqlCopy.value ? insertText : undefined,
  });

  const view: MenuItem[] = [];
  if (rowClickable(row) && (navigates(row) || rowRef(row)))
    view.push({
      label: "Open",
      appIcon: { type: "lucide", value: "arrow-up-right" },
      command: () => emit("select", row),
    });
  if (col)
    view.push({
      label: "View value",
      appIcon: { type: "lucide", value: "text-search" },
      command: () => viewCell(row, col),
    });
  view.push({
    label: detailEnabled.value ? "View details" : "View row",
    appIcon: { type: "lucide", value: "panel-right-open" },
    command: () =>
      detailEnabled.value ? (detailRow.value = row) : viewRow(row),
  });
  view.push({
    label: "Copy",
    appIcon: { type: "lucide", value: "copy" },
    items: copyItems,
  });

  const filter = filterMenuItems(
    col,
    col ? cellText(row, col, relativeNow.value) : "",
    (exclude) => col && applyFilter(valueFilter(col, row[col.key], exclude)),
  );

  const edit: MenuItem[] = [];
  if (n === 1 && col && canJsonEditCell(col))
    edit.push({
      label: "Edit value",
      appIcon: { type: "lucide", value: "pencil" },
      command: () => openJsonEdit(row, col),
    });
  if (n === 1 && showDeleteColumn.value && canDelete(row))
    edit.push({
      label: staged.value && isDeleted(row) ? "Undo delete" : "Delete row",
      appIcon: {
        type: "lucide",
        value: staged.value && isDeleted(row) ? "rotate-ccw" : "trash-2",
      },
      class: "text-red-600 dark:text-red-400",
      command: () => onDeleteClick(row),
    });

  return rowMenu.model(
    targets,
    [view, filter, edit].filter((s) => s.length),
  );
});

// --- live updates ------------------------------------------------------------

function hasServerViewState(): boolean {
  return Boolean(
    filterText.value.trim() ||
    sort.value.length ||
    where.value.length ||
    first.value > 0 ||
    pageSizeOverride.value !== undefined,
  );
}

let pendingEvents: ResourceEvent[] = [];
let flushHandle: number | undefined;
let watchRefreshHandle: ReturnType<typeof setTimeout> | undefined;

function scheduleWatchRefresh(): void {
  if (!active.value || watchRefreshHandle) return;
  watchRefreshHandle = setTimeout(() => {
    watchRefreshHandle = undefined;
    void refresh();
  }, 100);
}

const MAX_PENDING_EVENTS = 500;

function applyEvent(ev: ResourceEvent): void {
  if (pendingCount.value > 0) return; // don't clobber buffered staged edits
  // rAF is throttled while the document is occluded; fall back to a refetch
  // rather than letting the socket grow the buffer without bound.
  if (pendingEvents.length > MAX_PENDING_EVENTS) {
    pendingEvents = [];
    scheduleWatchRefresh();
    return;
  }
  pendingEvents.push(ev);
  if (flushHandle === undefined)
    flushHandle = requestAnimationFrame(flushEvents);
}

function flushEvents(): void {
  flushHandle = undefined;
  const batch = pendingEvents;
  pendingEvents = [];
  if (!batch.length || pendingCount.value > 0) return;
  const serverView = hasServerViewState();
  const index = new Map<string, number>();
  rows.value.forEach((r, i) => {
    const uid = rowRef(r)?.uid;
    if (uid) index.set(uid, i);
  });
  const next = rows.value.slice();
  const additions = new Map<string, Row>();
  const removed = new Set<number>();
  let refetch = false;
  for (const ev of batch) {
    const uid = ev.ref.uid;
    if (!uid) continue;
    const idx = index.get(uid);
    const type = String(ev.type).toLowerCase();
    if (type === "deleted") {
      if (idx !== undefined) removed.add(idx);
      additions.delete(uid);
    } else if (idx !== undefined) {
      // A visible row changed: patch it in place — no reorder (so rows the user is
      // reading don't jump) and no refetch, even under server sort/filter/paging.
      removed.delete(idx);
      if (ev.resource) next[idx] = { ...next[idx], ...(ev.resource as Row) };
    } else if (additions.has(uid)) {
      if (ev.resource) {
        const merged = { ...additions.get(uid)!, ...(ev.resource as Row) };
        assignRid(merged);
        additions.set(uid, merged);
      }
    } else if (type === "added" && ev.resource) {
      // A brand-new row. In a plain view, append it so existing rows keep their
      // place; under a server-side view its page/sort position is unknown, so fall
      // back to a single debounced refetch rather than guessing.
      if (serverView) refetch = true;
      else {
        const added = withRowRef(ev.resource as Row, ev.ref);
        assignRid(added);
        additions.set(uid, added);
      }
    }
    // A "modified" event for a row not on the current page is ignored — applying it
    // would invent a row that doesn't belong to this view.
  }
  const kept = removed.size ? next.filter((_, i) => !removed.has(i)) : next;
  const updated = additions.size ? [...kept, ...additions.values()] : kept;
  flash.compare(rows.value, updated);
  rows.value = updated;
  if (total.value !== undefined && (additions.size || removed.size)) {
    total.value = Math.max(0, total.value + additions.size - removed.size);
  }
  if (refetch) scheduleWatchRefresh();
}

let stopWatch: (() => void) | undefined;
function stopResourceWatch(): void {
  stopWatch?.();
  stopWatch = undefined;
}

function startWatch(): void {
  stopResourceWatch();
  if (!active.value) return;
  const ds = refreshMs.value > 0 ? undefined : watchSource.value;
  stopWatch = ds
    ? watchResource(props.connectionId, ds, resolveContext(), applyEvent)
    : undefined;
}

const refreshMs = computed(() => tableConfig.value?.refreshIntervalMs ?? 0);
const visibility = useDocumentVisibility();
const active = ref(true);
onActivated(() => {
  if (active.value) return;
  active.value = true;
  if (refreshMs.value === 0 && watchSource.value) {
    void refresh();
    startWatch();
  }
});
onDeactivated(() => {
  active.value = false;
  stopResourceWatch();
});

function canAutoRefresh(): boolean {
  if (!props.source || loading.value || committing.value) return false;
  if (refreshing.value) return false;
  // The edited cell can unmount without a complete/cancel event, so the flag is
  // only meaningful while its row is still on screen.
  if (editingRid.value && rows.value.some((r) => rid(r) === editingRid.value))
    return false;
  if (pendingCount.value > 0) return false;
  if (
    showInsert.value ||
    deleteTarget.value ||
    actionOutput.value ||
    jsonEdit.value
  )
    return false;
  if (detailRow.value) return false;
  return true;
}

useConnectionInvalidationRefresh({
  connectionId: () => props.connectionId,
  refresh,
  active,
  canRefresh: canAutoRefresh,
});

async function refresh(): Promise<void> {
  if (!canAutoRefresh()) return;
  const source = props.source;
  if (!source) return;
  const seq = ++loadSeq;
  refreshing.value = true;
  try {
    const page = await fetchPage<Row>(
      props.connectionId,
      source,
      resolveContext(),
      pageRequest(first.value),
    );
    if (seq !== loadSeq) return;
    page.items.forEach(assignRid);
    rememberNextCursor(first.value, page);
    const keep = new Set(selection.value.map(rid));
    flash.compare(rows.value, page.items);
    rows.value = page.items;
    selection.value = keep.size
      ? page.items.filter((r) => keep.has(rid(r)))
      : [];
    hasMore.value = Boolean(page.nextCursor);
    total.value = page.total;
    error.value = null;
  } catch {
    return;
  } finally {
    refreshing.value = false;
  }
}

const { pause: pausePoll, resume: resumePoll } = useIntervalFn(
  refresh,
  () => refreshMs.value || 1000,
  { immediate: false },
);

const { pause: pauseRelativeTime, resume: resumeRelativeTime } = useIntervalFn(
  () => {
    relativeNow.value = Date.now();
  },
  1000,
  { immediate: false },
);

vueWatch(
  () => refreshMs.value > 0 && active.value && visibility.value === "visible",
  (on, was) => {
    if (!on) {
      pausePoll();
      return;
    }
    if (was === false) void refresh(); // catch up after being paused
    resumePoll();
  },
  { immediate: true },
);

vueWatch(
  () =>
    hasRelativeTimeColumn.value &&
    active.value &&
    visibility.value === "visible",
  (on) => {
    if (!on) {
      pauseRelativeTime();
      return;
    }
    relativeNow.value = Date.now();
    resumeRelativeTime();
  },
  { immediate: true },
);

vueWatch(
  () => stateKey.value,
  () => {
    resetCursors();
    restoreTableState();
    layout.reload();
    rows.value = [];
    total.value = undefined;
    hasMore.value = false;
    error.value = null;
    selection.value = [];
    resetDynamicColumns();
    load(first.value);
    startWatch();
  },
  { immediate: true },
);

// Pause the live watch while the tab is hidden; on return, re-list to catch up on
// anything missed and resubscribe.
vueWatch(
  () => visibility.value === "visible",
  (visible) => {
    if (!active.value || refreshMs.value > 0 || !watchSource.value) return;
    if (visible) {
      load(first.value);
      startWatch();
    } else {
      stopResourceWatch();
    }
  },
);

// A dialog (an editor, a form) may have changed what this table lists, and its
// rows may carry versions the next edit relies on, so an unwatched table
// re-lists once the connection's dialog closes.
const dock = useDockStore();
vueWatch(
  () => Boolean(dock.states[props.connectionId]?.dialog),
  (open, wasOpen) => {
    if (wasOpen && !open && active.value && !watchSource.value) {
      void guardedLoad(first.value);
    }
  },
);

vueWatch([filterText, first, pageSizeOverride], () => saveTableState());
vueWatch(defaultPageSize, () => {
  if (pageSizeOverride.value === undefined && active.value) {
    applyQueryChange(() => {});
  }
});

let debounce: ReturnType<typeof setTimeout> | undefined;
function onFilter(): void {
  if (debounce) clearTimeout(debounce);
  debounce = setTimeout(() => applyQueryChange(() => {}), 250);
}

onUnmounted(() => {
  stopResourceWatch();
  pendingEvents = [];
  if (debounce) clearTimeout(debounce);
  if (watchRefreshHandle) clearTimeout(watchRefreshHandle);
  if (flushHandle !== undefined) cancelAnimationFrame(flushHandle);
  if (scrollFrame) cancelAnimationFrame(scrollFrame);
});
</script>

<template>
  <div class="flex h-full flex-col">
    <div
      class="@container flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-surface-200 px-4 py-2 dark:border-surface-800"
    >
      <div class="min-w-0 flex-1 basis-44 sm:w-56 sm:flex-none">
        <InputText
          v-model="filterText"
          type="search"
          placeholder="Filter…"
          aria-label="Filter rows"
          :class="inputClass"
          @input="onFilter"
        />
      </div>
      <span
        v-if="total != null"
        class="text-xs text-muted-color tabular-nums"
        data-test="table-total"
        >{{ total }} total</span
      >
      <Button
        v-if="editable && insertSource"
        type="button"
        size="small"
        severity="secondary"
        :disabled="loading || addRowLoading || !columns.length"
        :title="addRowTitle"
        @click="openInsert"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'plus' }"
          :size="14"
          :loading="addRowLoading"
        />
        Add row
      </Button>
      <ActionBar
        v-if="globalActions.length"
        primary
        :connection-id="connectionId"
        :actions="globalActions"
        :resource="resource"
        :scope="source?.params"
        @done="onActionDone"
      />
      <div class="ml-auto flex min-w-0 shrink items-center gap-2">
        <LastBulkResultButton :connection-id="connectionId" />
        <ColumnChooser v-if="columns.length > 1" :layout="layout" />
        <Button
          type="button"
          size="small"
          severity="secondary"
          variant="text"
          :aria-pressed="density === 'compact'"
          :title="density === 'compact' ? 'Comfortable rows' : 'Compact rows'"
          :aria-label="
            density === 'compact'
              ? 'Switch to comfortable rows'
              : 'Switch to compact rows'
          "
          data-test="table-density"
          @click="toggleDensity"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: density === 'compact' ? 'rows-3' : 'rows-4',
            }"
            :size="14"
          />
        </Button>
        <ExportMenu
          v-if="canExport"
          :name="source?.routeId ?? 'export'"
          :columns="visibleColumns.map((c) => c.key)"
          :rows="rows"
          :first="first"
          :total="total"
          :has-more="hasMore"
          :fetch-page="exportPageFetch"
        />
        <Button
          type="button"
          size="small"
          :disabled="loading"
          severity="secondary"
          title="Refresh"
          @click="guardedLoad(first)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'refresh-cw' }"
            :size="14"
            :loading="loading"
          />
          <span class="@max-md:hidden">Refresh</span>
        </Button>
      </div>
    </div>

    <div
      v-if="where.length"
      class="flex flex-wrap items-center gap-1.5 border-b border-surface-200 px-4 py-1.5 dark:border-surface-800"
      data-test="active-filters"
      role="group"
      aria-label="Column filters"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'filter' }"
        :size="13"
        class="text-muted-color"
      />
      <span
        v-for="f in where"
        :key="f.field"
        class="inline-flex items-center rounded-full border border-primary-200 bg-primary-50 text-xs text-primary-800 dark:border-primary-500/30 dark:bg-primary-500/10 dark:text-primary-200"
      >
        <Button
          type="button"
          size="small"
          variant="text"
          :pt="{
            root: 'max-w-72 truncate rounded-l-full py-0.5 pr-1 pl-2.5 text-xs text-inherit hover:bg-primary-100 dark:hover:bg-primary-500/20',
          }"
          :title="`Edit filter: ${describeFilter(f, columnLabel(f.field))}`"
          @click="
            colByKey.get(f.field) && openFilter($event, colByKey.get(f.field)!)
          "
        >
          {{ describeFilter(f, columnLabel(f.field)) }}
        </Button>
        <Button
          type="button"
          size="small"
          variant="text"
          :aria-label="`Remove filter on ${columnLabel(f.field)}`"
          :pt="{
            root: 'rounded-r-full py-0.5 pr-1.5 pl-0.5 text-inherit hover:bg-primary-100 dark:hover:bg-primary-500/20',
          }"
          data-test="remove-filter"
          @click="clearFilter(f.field)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="12" />
        </Button>
      </span>
      <Button
        v-if="where.length > 1"
        type="button"
        size="small"
        variant="text"
        severity="secondary"
        label="Clear all"
        @click="clearAllFilters"
      />
    </div>

    <div
      v-if="rowActions.length && selection.length"
      class="flex flex-wrap items-center gap-2 border-b border-surface-200 px-4 py-2 dark:border-surface-800"
    >
      <span class="text-xs text-muted-color"
        >{{ selection.length }} selected</span
      >
      <ActionBar
        :connection-id="connectionId"
        :actions="rowActions"
        :resource="
          selection.length === 1 ? (rowRef(selection[0]) ?? null) : null
        "
        :record="selection.length === 1 ? selection[0] : null"
        :records="selection"
        :panel="resource"
        :max-inline="2"
        @done="onActionDone"
      />
    </div>

    <div
      v-if="staged && pendingCount"
      class="flex flex-wrap items-center gap-2 gap-y-1 border-b border-amber-300 bg-amber-50 px-4 py-2 text-sm text-amber-800 dark:border-amber-500/40 dark:bg-amber-500/10 dark:text-amber-200"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'git-commit-horizontal' }"
        :size="14"
      />
      <span class="min-w-0"
        >{{ pendingCount }} unsaved
        {{ pendingCount === 1 ? "change" : "changes" }}</span
      >
      <div class="ml-auto flex shrink-0 gap-2">
        <Button
          type="button"
          size="small"
          label="Discard"
          severity="secondary"
          :disabled="committing"
          @click="stagedEdits.discard"
        />
        <Button
          type="button"
          size="small"
          label="Commit"
          :loading="committing"
          :disabled="committing"
          @click="stagedEdits.commit"
        />
      </div>
    </div>

    <p
      v-if="note"
      class="flex items-center gap-1.5 border-b border-surface-200 px-4 py-1.5 text-xs text-muted-color dark:border-surface-800"
      data-test="table-note"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'info' }"
        :size="12"
        class="shrink-0"
      />
      <span class="min-w-0">{{ note }}</span>
    </p>
    <div
      role="status"
      aria-live="polite"
      aria-atomic="true"
      class="sr-only"
      data-test="grid-announcer"
    >
      {{ announcer.message.value }}
    </div>
    <div
      ref="gridRoot"
      class="relative flex min-h-0 flex-1 flex-col overflow-hidden"
      :style="gridStyle"
      data-test="data-grid"
      :data-density="density"
      @scroll.capture="onGridScroll"
      @click.capture="onGridClickCapture"
      @dblclick="onGridDblClick"
      @mouseover="onCellHover"
    >
      <PanelError
        v-if="error && !rows.length"
        :message="error"
        retryable
        @retry="guardedLoad(first)"
      />
      <SkeletonList v-else-if="loading && !rows.length" :rows="8" />
      <PanelError
        v-else-if="error"
        class="border-b border-surface-200 dark:border-surface-800"
        :message="error"
        retryable
        @retry="guardedLoad(first)"
      />
      <DataTable
        v-if="rows.length || (!loading && !error)"
        ref="dataTable"
        v-model:selection="selection"
        v-model:context-menu-selection="contextMenuSelection"
        :value="rows"
        :data-key="RID"
        :edit-mode="editableCells ? 'cell' : undefined"
        lazy
        paginator
        :first="first"
        :rows="pageSize"
        :total-records="totalRecords"
        :rows-per-page-options="pageSizeOptions"
        paginator-template="RowsPerPageDropdown FirstPageLink PrevPageLink CurrentPageReport NextPageLink"
        :current-page-report-template="pageReport"
        sort-mode="multiple"
        removable-sort
        :multi-sort-meta="multiSortMeta"
        scrollable
        scroll-height="flex"
        :virtual-scroller-options="virtualOptions"
        :table-style="tableStyle"
        :table-props="gridProps"
        context-menu
        :row-class="rowClass"
        :pt="TABLE_PT"
        :pt-options="MERGE_PT"
        @sort="onSort"
        @page="onPage"
        @row-click="onRowClick"
        @row-contextmenu="onRowContextMenu"
        @cell-edit-init="onCellEditInit"
        @cell-edit-cancel="onCellEditCancel"
        @cell-edit-complete="onCellEditComplete"
      >
        <Column
          v-if="selectable"
          selection-mode="multiple"
          :header-style="selectBinding.style"
          :body-style="selectBinding.style"
          :pt="selectBinding.pt"
        />
        <Column
          v-for="col in visibleColumns"
          :key="col.key"
          :field="col.key"
          :sortable="col.sortable"
          :header-style="columnBindings.get(col.key)!.style"
          :body-style="columnBindings.get(col.key)!.style"
          :pt="columnBindings.get(col.key)!.pt"
        >
          <template #header>
            <ColumnHeader
              :col="col"
              :numeric="numericKeys.has(col.key)"
              :primary-key="primaryKeys.has(col.key)"
              :foreign-key="foreignKeys.get(col.key)"
              :filter="filterByField.get(col.key)"
              :filterable="Boolean(col.filterable)"
              :pinned="pinnedSet.has(col.key) && visibleColumns.length > 1"
              @filter="openFilter($event, col)"
              @menu="openHeaderMenu($event, col)"
              @reorder="(from) => layout.move(from, col.key)"
            />
            <ColumnResizeHandle
              :label="col.label"
              :width="layout.widthOf(col.key)"
              :min="MIN_COLUMN_PX"
              @resize="(px) => layout.setWidth(col.key, px)"
              @autofit="layout.autoFit(col.key)"
            />
          </template>
          <template #body="{ data }">
            <span
              data-test="table-cell-value"
              :class="cellClass(data as Row, col)"
              @dblclick="
                !canEditCell(col) &&
                !rowClickable(data as Row) &&
                viewCell(data as Row, col)
              "
            >
              <Button
                v-if="linkRef(data as Row, col)"
                type="button"
                size="small"
                text
                severity="secondary"
                tabindex="-1"
                :pt="{
                  root: 'inline-flex min-w-0 max-w-full items-center gap-1 p-0 text-primary-600 hover:underline dark:text-primary-400',
                }"
                @click.stop="openLink(linkRef(data as Row, col)!)"
              >
                <span class="truncate" data-cell-text>{{
                  display(data as Row, col)
                }}</span>
                <AppIcon
                  :icon="{ type: 'lucide', value: 'arrow-up-right' }"
                  :size="12"
                />
              </Button>
              <StatusBadge
                v-else-if="col.type === 'badge'"
                :value="(data as Row)[col.key]"
                :text="display(data as Row, col)"
                :severities="col.severities"
              />
              <BoolValue
                v-else-if="boolValue((data as Row)[col.key], col.type) !== null"
                :value="boolValue((data as Row)[col.key], col.type)!"
                :words="['true', 'false']"
                compact
              />
              <AppIcon
                v-else-if="col.type === 'icon' && iconCell(data as Row, col)"
                :icon="iconCell(data as Row, col)"
                :size="16"
              />
              <span v-else class="min-w-0 truncate" data-cell-text>{{
                display(data as Row, col)
              }}</span>
              <Button
                v-if="canJsonEditCell(col) && !linkRef(data as Row, col)"
                type="button"
                size="small"
                text
                rounded
                severity="secondary"
                title="Edit JSON"
                aria-label="Edit JSON"
                tabindex="-1"
                :pt="{
                  root: 'absolute top-1/2 right-0 -translate-y-1/2 bg-surface-0 p-0.5 opacity-0 transition-opacity group-hover/cell:opacity-100 focus:opacity-100 dark:bg-surface-900',
                }"
                @click.stop="openJsonEdit(data as Row, col)"
              >
                <AppIcon
                  :icon="{ type: 'lucide', value: 'pencil' }"
                  :size="13"
                />
              </Button>
            </span>
          </template>
          <template v-if="canInlineEditCell(col)" #editor="{ data, field }">
            <div class="flex w-full items-center">
              <Select
                v-if="col.editor === ColumnEditor.Select"
                v-model="data[field]"
                :options="col.options ?? []"
                option-label="label"
                option-value="value"
                class="w-full"
              />
              <div
                v-else-if="col.editor === ColumnEditor.Toggle"
                class="flex w-full items-center"
              >
                <ToggleSwitch v-model="data[field]" />
              </div>
              <InputText
                v-else-if="col.editor === ColumnEditor.Number"
                v-model="data[field]"
                inputmode="decimal"
                :class="inputClass"
                :placeholder="data[field] === null ? 'NULL' : undefined"
                autofocus
              />
              <Textarea
                v-else-if="col.editor === ColumnEditor.Textarea"
                v-model="data[field]"
                rows="3"
                class="w-full"
                autofocus
              />
              <InputText
                v-else
                v-model="data[field]"
                :class="inputClass"
                :placeholder="data[field] === null ? 'NULL' : undefined"
                autofocus
              />
              <Button
                v-if="col.nullable && data[field] !== null"
                type="button"
                size="small"
                text
                severity="secondary"
                label="NULL"
                title="Set NULL"
                aria-label="Set NULL"
                data-test="cell-set-null"
                class="ml-1 shrink-0"
                @mousedown.prevent
                @click="data[field] = null"
              />
            </div>
          </template>
        </Column>
        <Column
          v-if="showDeleteColumn"
          :header-style="deleteBinding.style"
          :body-style="deleteBinding.style"
          :pt="deleteBinding.pt"
        >
          <template #body="{ data }">
            <Button
              v-if="canDelete(data as Row)"
              type="button"
              size="small"
              text
              rounded
              :severity="
                staged && isDeleted(data as Row) ? 'secondary' : 'danger'
              "
              :title="
                staged && isDeleted(data as Row) ? 'Undo delete' : 'Delete row'
              "
              :aria-label="
                staged && isDeleted(data as Row) ? 'Undo delete' : 'Delete row'
              "
              :pt="{ root: ROW_ICON_BUTTON }"
              @click.stop="onDeleteClick(data as Row)"
            >
              <AppIcon
                :icon="{
                  type: 'lucide',
                  value:
                    staged && isDeleted(data as Row) ? 'rotate-ccw' : 'trash-2',
                }"
                :size="14"
                :class="staged && isDeleted(data as Row) ? '' : 'text-red-500'"
              />
            </Button>
          </template>
        </Column>
        <Column
          v-if="showDetailColumn"
          :header-style="detailBinding.style"
          :body-style="detailBinding.style"
          :pt="detailBinding.pt"
        >
          <template #body="{ data }">
            <Button
              type="button"
              size="small"
              text
              rounded
              severity="secondary"
              title="View details"
              :pt="{ root: ROW_ICON_BUTTON }"
              aria-label="View details"
              @click.stop="detailRow = data as Row"
            >
              <AppIcon
                :icon="{ type: 'lucide', value: 'panel-right-open' }"
                :size="15"
              />
            </Button>
          </template>
        </Column>
        <Column
          v-if="showMenuColumn"
          :header-style="menuBinding.style"
          :body-style="menuBinding.style"
          :pt="menuBinding.pt"
        >
          <template #header>
            <span class="sr-only">Row menu</span>
          </template>
          <template #body="{ data }">
            <Button
              type="button"
              size="small"
              text
              rounded
              severity="secondary"
              aria-haspopup="menu"
              aria-label="Row actions"
              title="Row actions"
              data-test="row-menu-button"
              :pt="{ root: ROW_ICON_BUTTON }"
              @click.stop="onRowMenuButton($event, data as Row)"
            >
              <AppIcon
                :icon="{ type: 'lucide', value: 'ellipsis-vertical' }"
                :size="15"
              />
            </Button>
          </template>
        </Column>
        <template #empty>{{ emptyText }}</template>
      </DataTable>
      <div
        v-if="scrollLeft"
        aria-hidden="true"
        class="pointer-events-none absolute top-0 bottom-12 left-0 z-[3] w-4 bg-gradient-to-r from-surface-950/10 to-transparent dark:from-black/40"
      />
      <Button
        v-if="scrollRight"
        type="button"
        size="small"
        severity="secondary"
        rounded
        aria-label="Scroll right to see more columns"
        title="More columns →"
        data-test="scroll-hint"
        :pt="{
          root: cn(
            'absolute right-2 z-20 border border-surface-200 bg-surface-0/90 p-1.5 shadow-md backdrop-blur hover:bg-surface-50 dark:border-surface-700 dark:bg-surface-900/90 motion-safe:transition-opacity',
            // Over the row-menu column's empty header, else clear of headers.
            showMenuColumn ? 'top-1' : 'bottom-14',
          ),
        }"
        @click="scrollByPage(1)"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'chevrons-right' }"
          :size="14"
        />
      </Button>
    </div>

    <ColumnFilterPopover
      ref="filterPopover"
      @apply="applyFilter"
      @clear="clearFilter"
    />
    <Menu ref="headerMenu" :model="headerItems" popup data-test="column-menu">
      <template #item="{ item, props: ip }">
        <a
          v-bind="ip.action"
          class="flex items-center gap-2 px-3 py-1.5"
          :class="item.disabled ? 'opacity-40' : ''"
        >
          <AppIcon
            v-if="item.icon"
            :icon="{ type: 'lucide', value: item.icon as string }"
            :size="14"
            class="text-muted-color"
          />
          <span>{{ item.label }}</span>
        </a>
      </template>
    </Menu>
    <ResourceContextMenu
      ref="contextMenu"
      :connection-id="connectionId"
      :menu="rowMenu"
      :model="menuModel"
      @hide="onMenuHide"
    />

    <Dialog
      v-model:visible="showInsert"
      modal
      header="Add row"
      :dismissable-mask="true"
      :pt="{ root: dialogRoot('max-w-lg') }"
    >
      <div class="flex max-h-[60vh] flex-col gap-3 overflow-auto p-1">
        <FormField
          v-for="f in insertFields"
          :key="f.key"
          :field="f"
          :model-value="insertDraft[f.key]"
          :error="insertErrors[f.key]"
          @update:model-value="setInsertValue(f.key, $event)"
        />
      </div>
      <template #footer>
        <Button
          type="button"
          size="small"
          label="Cancel"
          severity="secondary"
          @click="showInsert = false"
        />
        <Button
          type="button"
          size="small"
          label="Add row"
          :loading="inserting"
          :disabled="inserting"
          @click="submitInsert"
        />
      </template>
    </Dialog>

    <PrivilegedSaveDialog
      :save="privilegedSave"
      :connection-id="connectionId"
      :resource="resource"
      :record="deleteTarget"
    />

    <DeleteRowDialog
      :visible="!!deleteTarget && !privilegedDelete"
      :label="deleteRowLabel"
      :busy="deleteBusy"
      :error="deleteError"
      @cancel="closeDeleteDialog"
      @confirm="confirmDeleteRow"
    />

    <ActionOutputDialog :output="actionOutput" @close="actionOutput = null" />

    <JsonCellDialog
      :visible="!!jsonEdit"
      :title="jsonEdit ? `Edit ${jsonEdit.col.label}` : 'Edit JSON'"
      :text="jsonEdit?.text ?? ''"
      :error="jsonEdit?.error"
      :saving="jsonEdit?.saving"
      @update:visible="(v) => !v && closeJsonEdit()"
      @update:text="updateJsonEditText"
      @save="saveJsonEdit"
    />

    <RowDetailDialog
      :visible="!!detailRow"
      :title="detailTitle"
      :items="detailItems"
      @update:visible="(v) => !v && (detailRow = null)"
    />

    <ValueViewerDrawer
      :visible="!!viewer"
      :title="viewer?.title ?? ''"
      :subtitle="viewer?.subtitle"
      :value="viewer?.value"
      :text="viewer?.text ?? ''"
      @update:visible="(v) => !v && (viewer = null)"
    />
  </div>
</template>
