import { computed, ref, shallowRef } from "vue";
import type { Page } from "@/types/projection";
import type { KVEntry } from "./types";

// A keyspace can be unbounded, so the panel never follows the scan cursor to
// exhaustion: one bounded fill lands on open and every further page needs a
// "Load more" click, up to a hard in-memory cap past which the filter is the
// only way on.
const MAX_KEYS = 5000;
// A plugin page is a bounded number of scan round trips, not a bounded number of
// matches, so a selective filter over a large keyspace routinely comes back
// empty with a live cursor. Empty pages stay free: one gesture keeps pulling
// until it yields a key, for at most this many pages.
const FILL_ATTEMPTS = 10;

function normalizeList(
  value: Page<KVEntry> | KVEntry[] | { items?: KVEntry[] },
) {
  if (Array.isArray(value)) return value;
  return value.items ?? [];
}

export interface KVKeysOptions {
  fetchPage: (cursor: string | undefined) => Promise<Page<KVEntry>>;
  onAdded: (added: KVEntry[]) => void;
  onReset: () => void;
  onRemoved: () => void;
}

// The loaded slice of the keyspace and its scan cursor.
export function useKVKeys(options: KVKeysOptions) {
  const entries = shallowRef<KVEntry[]>([]);
  const cursor = ref<string | undefined>(undefined);
  const loading = ref(false);
  const loadingMore = ref(false);
  const error = ref<string | null>(null);
  const seenKeys = new Set<string>();
  let loadGen = 0;

  const hasMore = computed(() => cursor.value !== undefined);
  const capped = computed(() => entries.value.length >= MAX_KEYS);
  const canLoadMore = computed(() => hasMore.value && !capped.value);
  const countLabel = computed(() => {
    const count = entries.value.length;
    const noun = count === 1 ? "key" : "keys";
    if (capped.value && hasMore.value) return `${count}+ ${noun}`;
    return hasMore.value
      ? `Showing ${count} ${noun} (+more)`
      : `${count} ${noun}`;
  });

  function reset(): void {
    entries.value = [];
    seenKeys.clear();
    cursor.value = undefined;
    options.onReset();
  }

  function appendPage(page: Page<KVEntry>): number {
    const added: KVEntry[] = [];
    for (const entry of normalizeList(page)) {
      if (seenKeys.size >= MAX_KEYS) break;
      if (seenKeys.has(entry.key)) continue;
      seenKeys.add(entry.key);
      added.push(entry);
    }
    cursor.value = page.nextCursor || undefined;
    if (!added.length) return 0;
    entries.value = entries.value.concat(added);
    options.onAdded(added);
    return added.length;
  }

  // Keeps following the cursor while the current gesture has produced nothing
  // at all, so a key that only appears deep in the keyspace is still reachable
  // without the user clicking "Load more" through a run of empty pages.
  async function fillEmptyPages(gen: number): Promise<void> {
    for (let attempt = 0; attempt < FILL_ATTEMPTS; attempt++) {
      if (!canLoadMore.value || gen !== loadGen) return;
      const page = await options.fetchPage(cursor.value);
      if (gen !== loadGen) return;
      if (appendPage(page) > 0) return;
    }
  }

  async function load(after: () => Promise<void>): Promise<void> {
    const gen = ++loadGen;
    loading.value = true;
    error.value = null;
    try {
      const page = await options.fetchPage(undefined);
      if (gen !== loadGen) return;
      reset();
      if (appendPage(page) === 0) await fillEmptyPages(gen);
      await after();
    } catch (e) {
      if (gen !== loadGen) return;
      error.value = (e as Error).message;
      // The rows on screen belong to the scan this reload was replacing, so the
      // cursor no longer has an owner: drop it rather than let "Load more"
      // resume an abandoned scan into a list it does not match.
      cursor.value = undefined;
    } finally {
      if (gen === loadGen) loading.value = false;
    }
  }

  // One bounded fill per invocation: the cursor is never followed to
  // exhaustion, and the in-memory cap stops paging even if the user keeps
  // clicking. A reload in flight blocks paging outright — its cursor belongs to
  // the scan that is about to be discarded, so appending its page would splice
  // keys from the old scan into the new one.
  async function loadMore(onError: (e: Error) => void): Promise<void> {
    if (!canLoadMore.value || loadingMore.value || loading.value) return;
    const gen = loadGen;
    loadingMore.value = true;
    try {
      const page = await options.fetchPage(cursor.value);
      if (gen !== loadGen) return;
      if (appendPage(page) === 0) await fillEmptyPages(gen);
    } catch (e) {
      if (gen !== loadGen) return;
      onError(e as Error);
    } finally {
      loadingMore.value = false;
    }
  }

  // A mutation patches the keys in memory instead of rescanning from the first
  // page, so a key found deep in the keyspace stays where the user left it.
  function upsert(entry: KVEntry): void {
    const at = entries.value.findIndex((e) => e.key === entry.key);
    if (at >= 0) {
      const next = entries.value.slice();
      next[at] = { ...next[at], ...entry };
      entries.value = next;
      return;
    }
    seenKeys.add(entry.key);
    entries.value = [entry, ...entries.value];
    options.onAdded([entry]);
  }

  // Returns the entry that takes the removed one's place in the list.
  function remove(key: string): KVEntry | null {
    const at = entries.value.findIndex((e) => e.key === key);
    if (at < 0) return null;
    entries.value = entries.value.filter((e) => e.key !== key);
    seenKeys.delete(key);
    options.onRemoved();
    return entries.value[Math.min(at, entries.value.length - 1)] ?? null;
  }

  function find(key: string): KVEntry | undefined {
    return entries.value.find((e) => e.key === key);
  }

  return {
    entries,
    loading,
    loadingMore,
    error,
    hasMore,
    capped,
    canLoadMore,
    countLabel,
    load,
    loadMore,
    upsert,
    remove,
    find,
  };
}
