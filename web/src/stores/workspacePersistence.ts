import { ROW_REF } from "@/types/projection";
import type { ResourceIdentity, Row } from "../types/projection";
import { savedDockId, type DockItem } from "./dock";
import type { OpenView, TableViewState } from "./workspace";
import type { ColumnLayoutState } from "../panels/table/columns/useColumnLayout";

export const WORKSPACE_STORAGE_PREFIX = "shellcn:workspace:v1:";
const MAX_SUMMARY_VALUE_LENGTH = 128;

export interface PersistedConnectionView {
  activeTab?: string;
  activeViewId?: string;
  views: OpenView[];
}

export interface PersistedDock {
  items: DockItem[];
  activeId?: string;
  sideActiveId?: string;
  collapsed: boolean;
  height: number;
  sideSize?: number;
}

export interface WorkspaceSnapshot {
  views: Record<string, PersistedConnectionView>;
  layouts: Record<string, { treeSidebarWidth: number }>;
  dock: Record<string, PersistedDock>;
  // Per-table column layouts (order, hidden, widths, pin): column keys and
  // pixel widths only. Filters and sorts can hold values and stay in memory.
  tableColumns: Record<string, ColumnLayoutState>;
}

interface SnapshotSource {
  views: Record<string, PersistedConnectionView>;
  layouts: Record<string, { treeSidebarWidth: number }>;
  dock: Record<string, PersistedDock & { dialog?: unknown }>;
  tables?: Record<string, TableViewState>;
}

const MAX_SAVED_TABLES = 200;

function strings(value: unknown): string[] | undefined {
  return Array.isArray(value) && value.every((v) => typeof v === "string")
    ? value
    : undefined;
}

// columnLayout keeps only the shape a layout may have, so a tampered or old
// snapshot cannot put anything else into a table's state.
export function columnLayout(value: unknown): ColumnLayoutState | null {
  if (!isRecord(value)) return null;
  const out: ColumnLayoutState = {};
  const order = strings(value.order);
  const hidden = strings(value.hidden);
  const pinned = strings(value.pinned);
  if (order?.length) out.order = order;
  if (hidden?.length) out.hidden = hidden;
  if (pinned) out.pinned = pinned;
  if (isRecord(value.widths)) {
    const widths: Record<string, number> = {};
    for (const [k, w] of Object.entries(value.widths)) {
      if (typeof w === "number" && Number.isFinite(w) && w > 0) widths[k] = w;
    }
    if (Object.keys(widths).length) out.widths = widths;
  }
  return Object.keys(out).length ? out : null;
}

function identityRow(ref: ResourceIdentity): Row {
  return {
    [ROW_REF]: ref,
    name: ref.name,
    uid: ref.uid,
    namespace: ref.namespace,
    scope: ref.scope,
  };
}

// Only the identity and the allowlisted fields the detail gates its tabs and
// actions on (its status field and condition fields, recorded on the view when
// it was opened) are kept until the restored view refetches its row. Any other
// row field could hold a command line, URL or secret and never reaches
// localStorage.
function summaryRow(
  row: Row | undefined,
  ref: ResourceIdentity,
  gateFields: string[] = [],
): Row {
  const out: Row = identityRow(ref);
  if (!row) return out;
  for (const key of gateFields) {
    if (key in out || !Object.hasOwn(row, key)) continue;
    const value = row[key];
    const scalar =
      typeof value === "boolean" ||
      typeof value === "number" ||
      (typeof value === "string" && value.length <= MAX_SUMMARY_VALUE_LENGTH);
    if (scalar) out[key] = value;
  }
  return out;
}

function persistView(view: OpenView): OpenView {
  const out: OpenView = { ...view };
  delete out.lastActive;
  delete out.restored;
  if (view.ref) out.row = summaryRow(view.row, view.ref, view.gateFields);
  else delete out.row;
  return out;
}

// Dock records are arbitrary rows, so only the resource identity is kept.
// Values derived from an action response are stale after a reload and may be
// one-off tokens, so they never reach storage: params are dropped, the id keeps
// only a digest and the title falls back to the action's label. The item
// restores as a placeholder.
function persistDockItem(item: DockItem): DockItem {
  const out: DockItem = {
    ...item,
    record: item.resource ? identityRow(item.resource) : null,
  };
  delete out.held;
  if (item.fromResponse) {
    out.id = savedDockId(item);
    out.title = item.restoreTitle ?? "Closed session";
    out.source = { ...item.source, params: {} };
  }
  return out;
}

function savedActiveId(
  items: DockItem[],
  activeId: string | undefined,
): string | undefined {
  const active = items.find((i) => i.id === activeId);
  return active?.fromResponse ? savedDockId(active) : activeId;
}

export function snapshotWorkspace(source: SnapshotSource): WorkspaceSnapshot {
  const views: WorkspaceSnapshot["views"] = {};
  for (const [id, c] of Object.entries(source.views)) {
    if (!c.views.length && !c.activeTab) continue;
    views[id] = {
      activeTab: c.activeTab,
      activeViewId: c.activeViewId,
      views: c.views.map(persistView),
    };
  }
  const dock: WorkspaceSnapshot["dock"] = {};
  for (const [id, d] of Object.entries(source.dock)) {
    if (!d.items.length) continue;
    dock[id] = {
      items: d.items.map(persistDockItem),
      activeId: savedActiveId(d.items, d.activeId),
      collapsed: d.collapsed,
      height: d.height,
      sideActiveId: savedActiveId(d.items, d.sideActiveId),
      sideSize: d.sideSize,
    };
  }
  const tableColumns: WorkspaceSnapshot["tableColumns"] = {};
  const tables = Object.entries(source.tables ?? {}).slice(-MAX_SAVED_TABLES);
  for (const [key, state] of tables) {
    const layout = columnLayout(state.columns);
    if (layout) tableColumns[key] = layout;
  }
  return { views, layouts: { ...source.layouts }, dock, tableColumns };
}

export function parseWorkspaceSnapshot(
  raw: string | null,
): WorkspaceSnapshot | null {
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as Partial<WorkspaceSnapshot>;
    if (!parsed || typeof parsed !== "object") return null;
    return {
      views: isRecord(parsed.views) ? parsed.views : {},
      layouts: isRecord(parsed.layouts) ? parsed.layouts : {},
      dock: isRecord(parsed.dock) ? parsed.dock : {},
      tableColumns: isRecord(parsed.tableColumns) ? parsed.tableColumns : {},
    };
  } catch {
    return null;
  }
}

function isRecord<T>(value: unknown): value is Record<string, T> {
  return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

export function workspaceStorageKey(userId: string): string {
  return `${WORKSPACE_STORAGE_PREFIX}${userId}`;
}
