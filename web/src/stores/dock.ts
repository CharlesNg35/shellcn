import { defineStore } from "pinia";
import { ref } from "vue";
import { registerSessionCleanup } from "./session";
import { fnv1a } from "../lib/hash";
import {
  PanelType,
  type DataSource,
  type Icon,
  type Row,
  type ResourceIdentity,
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
  // Counts re-runs: a one-shot task opened again runs anew instead of showing
  // its last outcome.
  run?: number;
  // The task the item shows ended in failure.
  failed?: boolean;
}

// mountKey is what the dock mounts an item under, so a re-run remounts it.
export function mountKey(item: DockItem): string {
  return item.run ? `${item.id}#${item.run}` : item.id;
}

interface DockState {
  items: DockItem[];
  activeId?: string;
  collapsed: boolean;
  height: number;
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
      };
    return states.value[id];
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
      s.items.splice(idx, 1, { ...item, pinned: s.items[idx].pinned });
    } else if (item.panel === PanelType.TaskProgress) {
      const prev = s.items[idx];
      s.items.splice(idx, 1, {
        ...item,
        pinned: prev.pinned,
        run: (prev.run ?? 0) + 1,
      });
    }
    s.activeId = item.id;
    s.collapsed = false;
  }

  function close(id: string, itemId: string): void {
    const s = state(id);
    const idx = s.items.findIndex((i) => i.id === itemId);
    if (idx < 0) return;
    s.items.splice(idx, 1);
    if (s.activeId === itemId) {
      s.activeId = s.items[Math.min(idx, s.items.length - 1)]?.id;
    }
  }

  function activate(id: string, itemId: string): void {
    const s = state(id);
    if (s.items.some((i) => i.id === itemId)) {
      s.activeId = itemId;
      s.collapsed = false;
    }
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
    next: Record<string, Omit<DockState, "dialog"> | undefined>,
  ): void {
    for (const [id, d] of Object.entries(next)) {
      if (!d || states.value[id]?.items.length) continue;
      const items = (d.items ?? [])
        .filter((i) => i && typeof i.id === "string")
        .map((i) => ({
          ...i,
          held: Boolean(i.requiresConfirm || i.fromResponse),
        }));
      states.value[id] = {
        items,
        activeId: items.some((i) => i.id === d.activeId)
          ? d.activeId
          : items[0]?.id,
        collapsed: Boolean(d.collapsed),
        height: Math.max(
          MIN_HEIGHT,
          Math.min(MAX_HEIGHT, Number(d.height) || DEFAULT_HEIGHT),
        ),
      };
    }
  }

  function markFailed(id: string, itemId: string, failed: boolean): void {
    const item = states.value[id]?.items.find((i) => i.id === itemId);
    if (item) item.failed = failed || undefined;
  }

  // dismissFailed closes the failed task panels an action opened; its items
  // are keyed "<action id>:…".
  function dismissFailed(id: string, actionId: string): void {
    const s = states.value[id];
    if (!s) return;
    for (const item of s.items.filter(
      (i) => i.failed && i.id.startsWith(`${actionId}:`),
    ))
      close(id, item.id);
  }

  function reset(): void {
    states.value = {};
  }

  registerSessionCleanup("dock", reset);

  return {
    states,
    state,
    open,
    close,
    activate,
    resume,
    togglePinned,
    toggleCollapsed,
    setHeight,
    openDialog,
    closeDialog,
    hydrate,
    markFailed,
    dismissFailed,
    reset,
  };
});
