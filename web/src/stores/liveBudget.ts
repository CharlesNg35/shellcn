import { defineStore } from "pinia";
import { useStorage } from "@vueuse/core";
import { computed, ref, watch } from "vue";
import {
  DEFAULT_LIVE_SESSION_BUDGET,
  MAX_LIVE_SESSION_BUDGET,
  MIN_LIVE_SESSION_BUDGET,
} from "./sessionLimits";
import { announceLifecycle } from "./lifecycleNotices";
import { registerSessionCleanup } from "./session";

export interface LiveEntryOptions {
  title?: string;
  evict: () => void;
}

interface LiveEntry {
  title: string;
  evict: () => void;
  lastUsed: number;
  visible: Set<unknown>;
  pinned: Set<unknown>;
}

export function clampLiveBudget(value: unknown): number {
  const n = Math.round(Number(value));
  if (!Number.isFinite(n)) return DEFAULT_LIVE_SESSION_BUDGET;
  return Math.min(
    MAX_LIVE_SESSION_BUDGET,
    Math.max(MIN_LIVE_SESSION_BUDGET, n),
  );
}

// Caps how many live sessions (stream sockets, desktops) stay connected at once.
// Hidden panels keep their session until the budget overflows; then the least
// recently used one that is neither visible nor pinned is disconnected and the
// user is told, instead of anything being dropped silently.
export const useLiveBudgetStore = defineStore("liveBudget", () => {
  const storedLimit = useStorage(
    "shellcn:live-session-budget",
    DEFAULT_LIVE_SESSION_BUDGET,
  );
  const limit = computed({
    get: () => clampLiveBudget(storedLimit.value),
    set: (value: number) => {
      storedLimit.value = clampLiveBudget(value);
    },
  });
  const entries = new Map<string, LiveEntry>();
  const count = ref(0);
  let clock = 0;

  function tick(): number {
    clock += 1;
    return clock;
  }

  function sync(): void {
    count.value = entries.size;
  }

  function register(key: string, options: LiveEntryOptions): void {
    const existing = entries.get(key);
    if (existing) {
      existing.evict = options.evict;
      if (options.title) existing.title = options.title;
      existing.lastUsed = tick();
    } else {
      entries.set(key, {
        title: options.title || "Live session",
        evict: options.evict,
        lastUsed: tick(),
        visible: new Set(),
        pinned: new Set(),
      });
    }
    sync();
    enforce(key);
  }

  function unregister(key: string): void {
    if (entries.delete(key)) sync();
  }

  function has(key: string): boolean {
    return entries.has(key);
  }

  function setVisible(key: string, holder: unknown, visible: boolean): void {
    const entry = entries.get(key);
    if (!entry) return;
    if (visible) entry.visible.add(holder);
    else entry.visible.delete(holder);
    entry.lastUsed = tick();
  }

  function setPinned(key: string, holder: unknown, pinned: boolean): void {
    const entry = entries.get(key);
    if (!entry) return;
    if (pinned) entry.pinned.add(holder);
    else entry.pinned.delete(holder);
  }

  function setTitle(key: string, title: string | undefined): void {
    const entry = entries.get(key);
    if (entry && title) entry.title = title;
  }

  function victim(protect?: string): [string, LiveEntry] | undefined {
    let best: [string, LiveEntry] | undefined;
    for (const candidate of entries) {
      const [key, entry] = candidate;
      if (key === protect || entry.visible.size || entry.pinned.size) continue;
      if (!best || entry.lastUsed < best[1].lastUsed) best = candidate;
    }
    return best;
  }

  function enforce(protect?: string): void {
    while (entries.size > limit.value) {
      const next = victim(protect);
      if (!next) return;
      const [key, entry] = next;
      entries.delete(key);
      sync();
      try {
        entry.evict();
      } finally {
        announceLifecycle({
          summary: `Disconnected “${entry.title}” to save resources`,
          detail: `At most ${limit.value} live sessions stay connected. Open the tab and choose Reconnect to resume it.`,
        });
      }
    }
  }

  watch(limit, () => enforce());

  function reset(): void {
    entries.clear();
    sync();
  }

  registerSessionCleanup("liveBudget", reset);

  return {
    limit,
    count,
    register,
    unregister,
    has,
    setVisible,
    setPinned,
    setTitle,
    enforce,
    reset,
  };
});
