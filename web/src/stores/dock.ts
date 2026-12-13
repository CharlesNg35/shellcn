import { defineStore } from "pinia";
import { ref } from "vue";
import { registerSessionCleanup } from "./session";
import { fnv1a } from "../lib/hash";
import type {
  DataSource,
  Icon,
  PanelType,
  Row,
  ResourceIdentity,
} from "../types/projection";

export interface DockItem {
  id: string;
  title: string;
  icon?: Icon;
  panel: PanelType;
  source: DataSource;
  config?: Record<string, unknown>;
  resource?: ResourceIdentity | null;
  record?: Row | null;
  pinned?: boolean;
  // The opening action asked the user to confirm, so a restored item waits for
  // the user instead of reconnecting on its own.
  requiresConfirm?: boolean;
  // The opening action is critical: resuming it needs the typed target name.
  critical?: boolean;
  // Params were resolved from an action's response and are stale after a reload.
  fromResponse?: boolean;
  // A restored item that stays unmounted until the user resumes it.
  held?: boolean;
  // A title free of response values, used when a response-derived item is saved.
  restoreTitle?: string;
  // Items in the side group show in a pane beside the workspace instead of
  // the bottom dock.
  group?: DockGroup;
  // A workspace tab moved to the side pane. The workspace keeps rendering it,
  // so it moves without remounting; closing the item returns it.
  tabKey?: string;
}

export type DockGroup = "bottom" | "side";

export function groupOf(item: Pick<DockItem, "group">): DockGroup {
  return item.group === "side" ? "side" : "bottom";
}

interface DockState {
  items: DockItem[];
  activeId?: string;
  collapsed: boolean;
  height: number;
  sideActiveId?: string;
  // The item activated last in either pane, shown when the panes are merged.
  lastActiveId?: string;
  // The side pane's share of the workspace width, in percent.
  sideSize: number;
  dialog?: DockItem | null;
}

// The id a response-derived item is saved under: a digest, so response values
// never reach storage, that still matches the item the same action reopens.
export function savedDockId(item: Pick<DockItem, "id" | "source">): string {
  return `${item.source.routeId}:r${fnv1a(item.id)}`;
}

const MIN_HEIGHT = 120;
const MAX_HEIGHT = 800;
const DEFAULT_HEIGHT = 280;
const MIN_SIDE_SIZE = 20;
const MAX_SIDE_SIZE = 80;
const DEFAULT_SIDE_SIZE = 50;

function clampSide(size: number): number {
  return Math.max(MIN_SIDE_SIZE, Math.min(MAX_SIDE_SIZE, Math.round(size)));
}

// The workspace dock hosts panels (terminals, logs, editors) opened from actions
// as persistent closable tabs, independent of the main view. State is per
// connection so switching connections keeps each dock intact.
export const useDockStore = defineStore("dock", () => {
  const states = ref<Record<string, DockState>>({});

  function state(id: string): DockState {
    if (!states.value[id])
      states.value[id] = {
        items: [],
        collapsed: false,
        height: DEFAULT_HEIGHT,
        sideSize: DEFAULT_SIDE_SIZE,
      };
    return states.value[id];
  }

  function items(id: string, group: DockGroup): DockItem[] {
    return state(id).items.filter((i) => groupOf(i) === group);
  }

  function activeIdOf(id: string, group: DockGroup): string | undefined {
    const s = state(id);
    return group === "side" ? s.sideActiveId : s.activeId;
  }

  function setActive(id: string, group: DockGroup, itemId?: string): void {
    const s = state(id);
    if (itemId) s.lastActiveId = itemId;
    if (group === "side") s.sideActiveId = itemId;
    else {
      s.activeId = itemId;
      if (itemId) s.collapsed = false;
    }
  }

  // The item to show in a group once `leaving` is gone from it: its neighbour.
  function successor(id: string, group: DockGroup, leaving: string) {
    const list = items(id, group);
    const idx = list.findIndex((i) => i.id === leaving);
    const rest = list.filter((i) => i.id !== leaving);
    return rest[Math.min(Math.max(idx, 0), rest.length - 1)]?.id;
  }

  // Running the action again for a held item replaces the placeholder, so the
  // user is not asked twice and stale params are not kept.
  function open(id: string, item: DockItem): void {
    const s = state(id);
    const saved = item.fromResponse ? savedDockId(item) : undefined;
    const idx = s.items.findIndex(
      (i) => i.id === item.id || (i.held && i.id === saved),
    );
    if (idx < 0) s.items.push(item);
    else if (s.items[idx].held) {
      s.items.splice(idx, 1, {
        ...item,
        pinned: s.items[idx].pinned,
        group: s.items[idx].group,
      });
    }
    const opened = s.items.find((i) => i.id === item.id);
    setActive(id, opened ? groupOf(opened) : "bottom", item.id);
  }

  function close(id: string, itemId: string): void {
    const s = state(id);
    const item = s.items.find((i) => i.id === itemId);
    if (!item) return;
    const group = groupOf(item);
    const next = successor(id, group, itemId);
    s.items.splice(s.items.indexOf(item), 1);
    if (activeIdOf(id, group) === itemId) setActive(id, group, next);
  }

  function activate(id: string, itemId: string): void {
    const item = state(id).items.find((i) => i.id === itemId);
    if (item) setActive(id, groupOf(item), itemId);
  }

  // Moves an item to the other pane without reopening it, so a live session
  // keeps running.
  function move(id: string, itemId: string, group: DockGroup): void {
    const item = state(id).items.find((i) => i.id === itemId);
    if (!item || groupOf(item) === group) return;
    if (item.tabKey) {
      close(id, itemId);
      return;
    }
    const from = groupOf(item);
    const next = successor(id, from, itemId);
    item.group = group === "side" ? "side" : undefined;
    if (activeIdOf(id, from) === itemId) setActive(id, from, next);
    setActive(id, group, itemId);
  }

  function setSideSize(id: string, size: number): void {
    state(id).sideSize = clampSide(size);
  }

  function resume(id: string, itemId: string): void {
    const item = state(id).items.find((i) => i.id === itemId);
    if (item && !item.fromResponse) item.held = false;
  }

  function togglePinned(id: string, itemId: string): void {
    const item = state(id).items.find((i) => i.id === itemId);
    if (item) item.pinned = !item.pinned;
  }

  function toggleCollapsed(id: string): void {
    const s = state(id);
    s.collapsed = !s.collapsed;
  }

  function setHeight(id: string, height: number): void {
    state(id).height = Math.max(
      MIN_HEIGHT,
      Math.min(MAX_HEIGHT, Math.round(height)),
    );
  }

  function openDialog(id: string, item: DockItem): void {
    state(id).dialog = item;
  }

  function closeDialog(id: string): void {
    state(id).dialog = null;
  }

  function hydrate(
    next: Record<
      string,
      | (Omit<DockState, "dialog" | "sideSize"> & { sideSize?: number })
      | undefined
    >,
  ): void {
    for (const [id, d] of Object.entries(next)) {
      if (!d || states.value[id]?.items.length) continue;
      const items = (d.items ?? [])
        .filter((i) => i && typeof i.id === "string")
        .map((i) => ({
          ...i,
          held: Boolean(i.requiresConfirm || i.fromResponse),
        }));
      const bottom = items.filter((i) => groupOf(i) === "bottom");
      const side = items.filter((i) => groupOf(i) === "side");
      states.value[id] = {
        items,
        activeId: bottom.some((i) => i.id === d.activeId)
          ? d.activeId
          : bottom[0]?.id,
        sideActiveId: side.some((i) => i.id === d.sideActiveId)
          ? d.sideActiveId
          : side[0]?.id,
        sideSize: clampSide(Number(d.sideSize) || DEFAULT_SIDE_SIZE),
        collapsed: Boolean(d.collapsed),
        height: Math.max(
          MIN_HEIGHT,
          Math.min(MAX_HEIGHT, Number(d.height) || DEFAULT_HEIGHT),
        ),
      };
    }
  }

  function reset(): void {
    states.value = {};
  }

  registerSessionCleanup("dock", reset);

  return {
    states,
    state,
    items,
    activeIdOf,
    open,
    close,
    activate,
    move,
    setSideSize,
    resume,
    togglePinned,
    toggleCollapsed,
    setHeight,
    openDialog,
    closeDialog,
    hydrate,
    reset,
  };
});
