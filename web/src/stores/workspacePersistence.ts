import type { ResourceIdentity, Row } from "../types/projection";
import type { DockItem } from "./dock";
import type { OpenView } from "./workspace";

export const WORKSPACE_STORAGE_PREFIX = "shellcn:workspace:v1:";
const MAX_PERSISTED_RECORD_BYTES = 4096;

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

// Rows are live data: only the identity is kept, and the detail view refetches
// the rest when it is shown again.
function persistView(view: OpenView): OpenView {
  const out: OpenView = { ...view };
  delete out.lastActive;
  if (view.ref) out.row = identityRow(view.ref);
  else delete out.row;
  return out;
}

function persistDockItem(item: DockItem): DockItem {
  const out: DockItem = { ...item };
  if (item.record) {
    const size = JSON.stringify(item.record).length;
    if (size > MAX_PERSISTED_RECORD_BYTES) {
      out.record = item.resource ? identityRow(item.resource) : null;
    }
  }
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
