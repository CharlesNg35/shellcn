import type { ResourceIdentity, Row } from "../types/projection";
import type { DockItem } from "./dock";
import type { OpenView } from "./workspace";

export const WORKSPACE_STORAGE_PREFIX = "shellcn:workspace:v1:";
const MAX_SUMMARY_VALUE_LENGTH = 128;
const MAX_SUMMARY_FIELDS = 24;
const SENSITIVE_FIELD =
  /pass|secret|token|key|credential|cert|auth|cookie|session|env|private|data|value|body|content/i;

export interface PersistedConnectionView {
  activeTab?: string;
  activeViewId?: string;
  views: OpenView[];
}

export interface PersistedDock {
  items: DockItem[];
  activeId?: string;
  collapsed: boolean;
  height: number;
}

export interface WorkspaceSnapshot {
  views: Record<string, PersistedConnectionView>;
  layouts: Record<string, { treeSidebarWidth: number }>;
  dock: Record<string, PersistedDock>;
}

interface SnapshotSource {
  views: Record<string, PersistedConnectionView>;
  layouts: Record<string, { treeSidebarWidth: number }>;
  dock: Record<string, PersistedDock & { dialog?: unknown }>;
}

function identityRow(ref: ResourceIdentity): Row {
  return {
    ref,
    name: ref.name,
    uid: ref.uid,
    namespace: ref.namespace,
    scope: ref.scope,
  };
}

// Short scalar status fields (state, phase, type) gate detail tabs and actions
// until the restored view refetches its row. Anything that may hold a secret or
// bulk data never reaches localStorage.
function summaryRow(row: Row | undefined, ref: ResourceIdentity): Row {
  const out: Row = identityRow(ref);
  if (!row) return out;
  let kept = 0;
  for (const [key, value] of Object.entries(row)) {
    if (kept >= MAX_SUMMARY_FIELDS) break;
    if (key in out || SENSITIVE_FIELD.test(key)) continue;
    const scalar =
      typeof value === "boolean" ||
      typeof value === "number" ||
      (typeof value === "string" && value.length <= MAX_SUMMARY_VALUE_LENGTH);
    if (!scalar) continue;
    out[key] = value;
    kept += 1;
  }
  return out;
}

function persistView(view: OpenView): OpenView {
  const out: OpenView = { ...view };
  delete out.lastActive;
  delete out.restored;
  if (view.ref) out.row = summaryRow(view.row, view.ref);
  else delete out.row;
  return out;
}

// Dock records are arbitrary rows, so only the resource identity is kept.
// Params derived from an action response are stale after a reload and may be
// one-off tokens, so they are dropped; the item restores as a placeholder.
function persistDockItem(item: DockItem): DockItem {
  const out: DockItem = {
    ...item,
    record: item.resource ? identityRow(item.resource) : null,
  };
  delete out.held;
  if (item.fromResponse) out.source = { ...item.source, params: {} };
  return out;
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
      activeId: d.activeId,
      collapsed: d.collapsed,
      height: d.height,
    };
  }
  return { views, layouts: { ...source.layouts }, dock };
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
