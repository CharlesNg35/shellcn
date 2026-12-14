import { computed, reactive, type ComputedRef } from "vue";
import type { StageRect } from "./usePersistentStagePanel";

export interface StageHandle {
  key: string;
  connectionId: string;
}

// What the registry keeps on every entry, beside the panel's own handle.
export interface StageState {
  active: boolean;
  rect: StageRect | null;
  lastUsed: number;
  signature: string;
}

export interface StageRegistryOptions<H extends StageHandle, E> {
  // Inactive entries beyond this many are dropped, least recently used first.
  max: number;
  // Entries rebuild when this changes for a registered handle.
  signature: (handle: H) => string;
  create: (handle: H, state: StageState) => E;
  rebuild: (entry: E) => void;
  // Releases what an entry holds before it is dropped.
  destroy?: (entry: E) => void;
}

export interface StageRegistry<
  H extends StageHandle,
  E extends H & StageState,
> {
  list: ComputedRef<E[]>;
  get: (key: string) => E | undefined;
  register: (handle: H) => void;
  activate: (key: string) => E | undefined;
  deactivate: (key: string) => void;
  unregister: (key: string) => void;
  updateRect: (key: string, rect: StageRect | null) => void;
  touch: (key: string) => E | undefined;
  disposeConnection: (connectionId: string) => void;
  clear: () => void;
}

// createStageRegistry keeps the live surfaces (iframes) that stage panels
// render outside their tab, keyed by panel: a hidden tab keeps its surface
// until the keep-alive budget evicts it.
export function createStageRegistry<
  H extends StageHandle,
  E extends H & StageState,
>(options: StageRegistryOptions<H, E>): StageRegistry<H, E> {
  const entries = reactive(new Map<string, E>()) as Map<string, E>;
  let clock = 0;
  const stamp = () => ++clock;

  function drop(entry: E): void {
    options.destroy?.(entry);
    entries.delete(entry.key);
  }

  function prune(): void {
    const inactive = Array.from(entries.values())
      .filter((entry) => !entry.active)
      .sort((a, b) => a.lastUsed - b.lastUsed);
    while (entries.size > options.max && inactive.length) {
      drop(inactive.shift()!);
    }
  }

  function touch(key: string): E | undefined {
    const entry = entries.get(key);
    if (entry) entry.lastUsed = stamp();
    return entry;
  }

  function register(handle: H): void {
    const signature = options.signature(handle);
    const existing = entries.get(handle.key);
    if (existing) {
      Object.assign(existing, handle, { active: true, lastUsed: stamp() });
      if (existing.signature !== signature) {
        existing.signature = signature;
        options.rebuild(existing);
      }
      prune();
      return;
    }
    const entry = reactive(
      options.create(handle, {
        active: true,
        rect: null,
        lastUsed: stamp(),
        signature,
      }) as object,
    ) as E;
    entries.set(handle.key, entry);
    options.rebuild(entry);
    prune();
  }

  return {
    list: computed(() => Array.from(entries.values())),
    get: (key) => entries.get(key),
    register,
    activate(key) {
      const entry = touch(key);
      if (entry) entry.active = true;
      return entry;
    },
    deactivate(key) {
      const entry = touch(key);
      if (!entry) return;
      entry.active = false;
      prune();
    },
    unregister(key) {
      const entry = touch(key);
      if (!entry) return;
      entry.active = false;
      entry.rect = null;
      prune();
    },
    updateRect(key, rect) {
      const entry = entries.get(key);
      if (entry) entry.rect = rect;
    },
    touch,
    disposeConnection(connectionId) {
      for (const entry of Array.from(entries.values())) {
        if (entry.connectionId === connectionId) drop(entry);
      }
    },
    clear() {
      for (const entry of entries.values()) options.destroy?.(entry);
      entries.clear();
    },
  };
}

// stageOverlayStyle pins a stage surface over its panel's slot, hidden (and
// click-through) while the panel is not showing it.
export function stageOverlayStyle(
  rect: StageRect | null,
  visible: boolean,
): Record<string, string> {
  return {
    position: "fixed",
    top: `${rect?.top ?? 0}px`,
    left: `${rect?.left ?? 0}px`,
    width: `${rect?.width ?? 0}px`,
    height: `${rect?.height ?? 0}px`,
    visibility: visible ? "visible" : "hidden",
    pointerEvents: visible ? "auto" : "none",
    zIndex: "30",
  };
}
