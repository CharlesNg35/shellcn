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

interface Presence {
  visible: Set<unknown>;
  pinned: Set<unknown>;
}

interface LiveEntry {
  title: string;
  evict: () => void;
  lastUsed: number;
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
  // Presence outlives a registration: a socket that drops and reconnects keeps
  // every holder's visible/pinned protection, not just the reconnecting one's.
  const presence = new Map<string, Presence>();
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
      });
    }
    sync();
    enforce(key);
  }

  function unregister(key: string): void {
    if (entries.delete(key)) sync();
  }

  function forget(key: string): void {
    unregister(key);
    presence.delete(key);
  }

  function presenceOf(key: string): Presence {
    let p = presence.get(key);
    if (!p) {
      p = { visible: new Set(), pinned: new Set() };
      presence.set(key, p);
    }
    return p;
  }

  function prune(key: string): void {
    const p = presence.get(key);
    if (p && !p.visible.size && !p.pinned.size) presence.delete(key);
  }

  function isProtected(key: string): boolean {
    const p = presence.get(key);
    return Boolean(p && (p.visible.size || p.pinned.size));
  }

  function has(key: string): boolean {
    return entries.has(key);
  }

  function setVisible(key: string, holder: unknown, visible: boolean): void {
    if (visible) presenceOf(key).visible.add(holder);
    else presence.get(key)?.visible.delete(holder);
    prune(key);
    const entry = entries.get(key);
    if (entry) entry.lastUsed = tick();
  }

  function setPinned(key: string, holder: unknown, pinned: boolean): void {
    if (pinned) presenceOf(key).pinned.add(holder);
    else presence.get(key)?.pinned.delete(holder);
    prune(key);
  }

  function setTitle(key: string, title: string | undefined): void {
    const entry = entries.get(key);
    if (entry && title) entry.title = title;
  }

  function victim(protect?: string): [string, LiveEntry] | undefined {
    let best: [string, LiveEntry] | undefined;
    for (const candidate of entries) {
      const [key, entry] = candidate;
      if (key === protect || isProtected(key)) continue;
      if (!best || entry.lastUsed < best[1].lastUsed) best = candidate;
    }
    return best;
  }

  function enforce(protect?: string): void {
    const evicted: string[] = [];
    try {
      while (entries.size > limit.value) {
        const next = victim(protect);
        if (!next) return;
        const [key, entry] = next;
        entries.delete(key);
        sync();
        evicted.push(entry.title);
        entry.evict();
      }
    } finally {
      announceEvictions(evicted);
    }
  }

  function announceEvictions(titles: string[]): void {
    if (!titles.length) return;
    const detail = `At most ${limit.value} live sessions stay connected. Open the tab and choose Reconnect to resume it.`;
    announceLifecycle(
      titles.length === 1
        ? { summary: `Disconnected “${titles[0]}” to save resources`, detail }
        : {
            summary: `Disconnected ${titles.length} live sessions to save resources`,
            detail: `${titles.map((t) => `“${t}”`).join(", ")}. ${detail}`,
          },
    );
  }

  watch(limit, () => enforce());

  function reset(): void {
    entries.clear();
    presence.clear();
    sync();
  }

  registerSessionCleanup("liveBudget", reset);

  return {
    limit,
    count,
    register,
    unregister,
    forget,
    has,
    setVisible,
    setPinned,
    setTitle,
    enforce,
    reset,
  };
});
