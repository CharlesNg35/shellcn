import { rowRef, withRowRef } from "@/types/projection";
import { defineStore } from "pinia";
import { ref } from "vue";
import { KEEP_ALIVE_WORKBENCH_TABS_MAX } from "./sessionLimits";
import { registerSessionCleanup } from "./session";
import { announceLifecycle } from "./lifecycleNotices";
import { closeScope, useCloseGuardsStore } from "./closeGuards";
import type {
  ColumnFilter,
  Icon,
  ResourceIdentity,
  Row,
  SortKey,
} from "../types/projection";
import type { ColumnLayoutState } from "../panels/table/columns/useColumnLayout";
import { columnLayout } from "./workspacePersistence";

export interface OpenView {
  id: string;
  title: string;
  subtitle?: string;
  icon?: Icon;
  kind: "detail" | "list";
  ref?: ResourceIdentity;
  row?: Row;
  resourceKind?: string;
  groupKey?: string;
  params?: Record<string, string>;
  preview?: boolean;
  pinned?: boolean;
  lastActive?: number;
  // Params of the list the detail was opened from, so its row can be refetched.
  listParams?: Record<string, string>;
  // The row came from a saved snapshot or a URL and must be refetched.
  restored?: boolean;
  // Row fields the detail gates its tabs and actions on; the only row fields
  // kept when the tab is saved.
  gateFields?: string[];
}

interface ConnectionView {
  activeTab?: string;
  views: OpenView[];
  activeViewId?: string;
}

interface ConnectionLayout {
  treeSidebarWidth: number;
  // The width to come back to when a hidden tree is shown again.
  treeSidebarRestore?: number;
}

export interface TableViewState {
  filterText: string;
  sort: SortKey[];
  where: ColumnFilter[];
  first: number;
  // Set only once the user picks a size for this table; otherwise the table
  // follows the default page size preference.
  pageSize?: number;
  columns?: ColumnLayoutState;
}

export const DEFAULT_TREE_SIDEBAR_WIDTH = 256;
export const MIN_TREE_SIDEBAR_WIDTH = 192;
export const MAX_TREE_SIDEBAR_WIDTH = 520;
export const TREE_SIDEBAR_COLLAPSE_THRESHOLD = Math.floor(
  MIN_TREE_SIDEBAR_WIDTH / 2,
);

export const useWorkspaceStore = defineStore("workspace", () => {
  const activeConnectionId = ref<string | null>(null);
  const recent = ref<string[]>([]);
  const guards = useCloseGuardsStore();
  const views = ref<Record<string, ConnectionView>>({});
  const layouts = ref<Record<string, ConnectionLayout>>({});
  const tableStates = ref<Record<string, TableViewState>>({});
  // Column layouts restored from the last session, applied when a table first
  // asks for its state in this one.
  let savedColumns: Record<string, ColumnLayoutState> = {};
  const connected = ref<Record<string, boolean>>({});
  const connectedOrder = ref<string[]>([]);
  let activationClock = 0;
  function touch(v: OpenView | undefined): void {
    if (!v) return;
    activationClock += 1;
    v.lastActive = activationClock;
  }

  // Closes least recently used tabs beyond the cap; the active and pinned tabs
  // and tabs holding guarded work are never closed, and the user is told which
  // tab went away.
  function enforceViewLimit(id: string, c: ConnectionView): void {
    while (c.views.length > KEEP_ALIVE_WORKBENCH_TABS_MAX) {
      let victim = -1;
      c.views.forEach((candidate, idx) => {
        if (
          candidate.id === c.activeViewId ||
          candidate.pinned ||
          guards.isGuarded(closeScope("view", id, candidate.id))
        )
          return;
        if (
          victim < 0 ||
          (candidate.lastActive ?? 0) < (c.views[victim].lastActive ?? 0)
        ) {
          victim = idx;
        }
      });
      if (victim < 0) return;
      const [closed] = c.views.splice(victim, 1);
      announceLifecycle({
        summary: `Closed “${closed.title}”`,
        detail: `At most ${KEEP_ALIVE_WORKBENCH_TABS_MAX} tabs stay open per connection. Pin a tab to keep it open.`,
      });
    }
  }

  function view(id: string): ConnectionView {
    if (!views.value[id]) views.value[id] = { views: [] };
    return views.value[id];
  }

  function layout(id: string): ConnectionLayout {
    if (!layouts.value[id]) {
      layouts.value[id] = {
        treeSidebarWidth: DEFAULT_TREE_SIDEBAR_WIDTH,
      };
    }
    return layouts.value[id];
  }

  function setTreeSidebarWidth(id: string, width: number): void {
    const next = Math.round(width);
    if (next <= TREE_SIDEBAR_COLLAPSE_THRESHOLD) {
      layout(id).treeSidebarWidth = 0;
      return;
    }
    layout(id).treeSidebarWidth =
      next < MIN_TREE_SIDEBAR_WIDTH
        ? MIN_TREE_SIDEBAR_WIDTH
        : Math.min(MAX_TREE_SIDEBAR_WIDTH, next);
  }

  function toggleTreeSidebar(id: string): void {
    const l = layout(id);
    if (l.treeSidebarWidth > 0) {
      l.treeSidebarRestore = l.treeSidebarWidth;
      l.treeSidebarWidth = 0;
      return;
    }
    l.treeSidebarWidth = l.treeSidebarRestore || DEFAULT_TREE_SIDEBAR_WIDTH;
  }

  function setConnected(id: string, on: boolean): void {
    if (on) {
      connected.value[id] = true;
      connectedOrder.value = [
        ...connectedOrder.value.filter((candidate) => candidate !== id),
        id,
      ];
      return;
    }
    delete connected.value[id];
    connectedOrder.value = connectedOrder.value.filter(
      (candidate) => candidate !== id,
    );
  }

  function isConnected(id: string): boolean {
    return Boolean(connected.value[id]);
  }

  function connectedIds(): string[] {
    const live = new Set(Object.keys(connected.value));
    connectedOrder.value = connectedOrder.value.filter((id) => live.has(id));
    for (const id of live) {
      if (!connectedOrder.value.includes(id)) connectedOrder.value.push(id);
    }
    return [...connectedOrder.value];
  }

  function open(id: string): void {
    activeConnectionId.value = id;
    recent.value = [id, ...recent.value.filter((r) => r !== id)].slice(0, 10);
    view(id);
  }

  function setActiveTab(id: string, tab: string): void {
    view(id).activeTab = tab;
  }

  function openView(id: string, v: OpenView): void {
    const c = view(id);
    if (!c.views.some((x) => x.id === v.id))
      c.views.push({ ...v, preview: false });
    c.activeViewId = v.id;
    touch(c.views.find((x) => x.id === v.id));
    enforceViewLimit(id, c);
  }

  function openPreviewView(id: string, v: OpenView): void {
    const c = view(id);
    const existing = c.views.find((x) => x.id === v.id);
    if (existing) {
      c.activeViewId = v.id;
      touch(existing);
      return;
    }
    const previewIdx = c.views.findIndex((x) => x.preview && !x.pinned);
    const preview: OpenView = { ...v, preview: true };
    if (
      previewIdx >= 0 &&
      guards.isGuarded(closeScope("view", id, c.views[previewIdx].id))
    ) {
      c.views[previewIdx].preview = false;
      c.views.push(preview);
    } else if (previewIdx >= 0) c.views.splice(previewIdx, 1, preview);
    else c.views.push(preview);
    c.activeViewId = v.id;
    touch(c.views.find((x) => x.id === v.id));
    enforceViewLimit(id, c);
  }

  function pinView(id: string, viewId: string): void {
    const tab = view(id).views.find((v) => v.id === viewId);
    if (tab) tab.preview = false;
  }

  function togglePinned(id: string, viewId: string): void {
    const tab = view(id).views.find((v) => v.id === viewId);
    if (!tab) return;
    tab.pinned = !tab.pinned;
    if (tab.pinned) tab.preview = false;
  }

  function closeView(id: string, viewId: string): void {
    const c = view(id);
    const idx = c.views.findIndex((v) => v.id === viewId);
    if (idx < 0) return;
    c.views.splice(idx, 1);
    if (c.activeViewId === viewId) {
      c.activeViewId = c.views[Math.min(idx, c.views.length - 1)]?.id;
    }
  }

  function activateView(id: string, viewId: string): void {
    const c = view(id);
    const tab = c.views.find((v) => v.id === viewId);
    if (!tab) return;
    c.activeViewId = viewId;
    touch(tab);
  }

  function setViews(id: string, next: OpenView[]): void {
    view(id).views = next;
  }

  function activeView(id: string): OpenView | undefined {
    const c = view(id);
    return c.views.find((v) => v.id === c.activeViewId);
  }

  function clearViews(id: string): void {
    const c = view(id);
    c.views = [];
    c.activeViewId = undefined;
  }

  function tableState(key: string, defaults: TableViewState): TableViewState {
    if (!tableStates.value[key]) {
      const columns = savedColumns[key];
      tableStates.value[key] = columns
        ? { ...defaults, columns }
        : { ...defaults };
    }
    return tableStates.value[key];
  }

  function setTableState(key: string, state: TableViewState): void {
    tableStates.value[key] = { ...state };
  }

  function hydrate(
    nextViews: Record<string, ConnectionView>,
    nextLayouts: Record<string, ConnectionLayout>,
    nextTableColumns: Record<string, unknown> = {},
  ): void {
    savedColumns = {};
    for (const [key, value] of Object.entries(nextTableColumns)) {
      const layout = columnLayout(value);
      if (layout) savedColumns[key] = layout;
    }
    for (const [id, c] of Object.entries(nextViews)) {
      if (views.value[id]?.views.length) continue;
      const restored = (c.views ?? [])
        .filter((v) => v && typeof v.id === "string")
        .map((v) => (v.kind === "detail" ? { ...v, restored: true } : v));
      views.value[id] = {
        activeTab: c.activeTab,
        views: restored,
        activeViewId: restored.some((v) => v.id === c.activeViewId)
          ? c.activeViewId
          : restored[0]?.id,
      };
    }
    for (const [id, l] of Object.entries(nextLayouts)) {
      if (layouts.value[id] || typeof l?.treeSidebarWidth !== "number") {
        continue;
      }
      layouts.value[id] = {
        treeSidebarWidth: l.treeSidebarWidth,
        treeSidebarRestore:
          typeof l.treeSidebarRestore === "number"
            ? l.treeSidebarRestore
            : undefined,
      };
    }
  }

  // Replaces a restored detail's saved summary row with the refetched one (or
  // keeps the summary when the row could not be found) and stops refetching.
  function markRefreshed(
    id: string,
    viewId: string,
    row?: Row,
    gateFields?: string[],
  ): void {
    const v = views.value[id]?.views.find((x) => x.id === viewId);
    if (!v) return;
    if (row) v.row = withRowRef(row, rowRef(row) ?? v.ref);
    if (gateFields) v.gateFields = gateFields;
    v.restored = false;
  }

  function reset(): void {
    activeConnectionId.value = null;
    recent.value = [];
    views.value = {};
    layouts.value = {};
    tableStates.value = {};
    savedColumns = {};
    connected.value = {};
    connectedOrder.value = [];
  }

  registerSessionCleanup("workspace", reset);

  return {
    activeConnectionId,
    recent,
    views,
    layouts,
    tableStates,
    connected,
    connectedOrder,
    reset,
    hydrate,
    markRefreshed,
    view,
    layout,
    setTreeSidebarWidth,
    toggleTreeSidebar,
    open,
    setConnected,
    isConnected,
    connectedIds,
    setActiveTab,
    openView,
    openPreviewView,
    pinView,
    togglePinned,
    closeView,
    activateView,
    setViews,
    activeView,
    clearViews,
    tableState,
    setTableState,
  };
});
