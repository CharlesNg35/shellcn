import { computed, ref, shallowRef } from "vue";
import type { FileEntry, Page } from "@/types/projection";

export type FileListPage = Page<FileEntry> & {
  path?: string;
  rootLabel?: string;
};

// A directory can hold far more entries than a tab can render: the panel takes
// one page on open and every further page needs an explicit "Load more" (or a
// scroll to the end), up to a cap past which the filter is the only way on.
export const PAGE_SIZE = 500;
export const MAX_LOADED_ENTRIES = 20000;

export interface DirectoryListingOptions {
  initialPath: string;
  fetchPage: (path: string, cursor?: string) => Promise<FileListPage>;
  onReset?: () => void;
  onError?: (e: unknown) => void;
}

export function parentPath(path: string): string {
  const normalized = path.replace(/\/+$/, "");
  if (!normalized || normalized === "/") return "/";
  const idx = normalized.lastIndexOf("/");
  return idx <= 0 ? "/" : normalized.slice(0, idx);
}

function resolvedListPath(requested: string, page: FileListPage): string {
  if (page.path) return page.path;
  const first = page.items[0]?.path;
  return first?.startsWith("/") ? parentPath(first) : requested;
}

function withNew(loaded: FileEntry[], page: FileEntry[]): FileEntry[] {
  const seen = new Set(loaded.map((e) => e.path));
  const added = page.filter((e) => !seen.has(e.path));
  if (!added.length) return loaded;
  return loaded.concat(added.slice(0, MAX_LOADED_ENTRIES - loaded.length));
}

export function useDirectoryListing(options: DirectoryListingOptions) {
  const cwd = ref(options.initialPath);
  const entries = shallowRef<FileEntry[]>([]);
  const loading = ref(false);
  const loadingMore = ref(false);
  const cursor = ref<string | undefined>(undefined);
  const error = ref<string | null>(null);
  const rootLabel = ref<string | undefined>(undefined);
  let request = 0;
  let refreshing = false;

  const hasMore = computed(() => cursor.value !== undefined);
  const capped = computed(() => entries.value.length >= MAX_LOADED_ENTRIES);
  const canLoadMore = computed(() => hasMore.value && !capped.value);
  const countLabel = computed(() => {
    const count = entries.value.length;
    const noun = count === 1 ? "item" : "items";
    if (capped.value) return `${count}+ ${noun}`;
    return hasMore.value
      ? `Showing ${count} ${noun} (+more)`
      : `${count} ${noun}`;
  });

  // keepState reloads the same folder after an operation without dropping the
  // user's filter, selection or open preview, and refetches as many pages as
  // were loaded so a refresh does not take back what "Load more" showed.
  async function load(path: string, keepState = false): Promise<void> {
    const current = ++request;
    const wanted = keepState ? entries.value.length : 0;
    refreshing = true;
    loading.value = !keepState;
    error.value = null;
    if (!keepState) {
      cursor.value = undefined;
      options.onReset?.();
    }
    let items: FileEntry[];
    let next: string | undefined;
    try {
      const page = await options.fetchPage(path);
      if (current !== request) return;
      items = page.items;
      next = page.nextCursor || undefined;
      cwd.value = resolvedListPath(path, page);
      rootLabel.value = page.rootLabel || undefined;
    } catch (e) {
      if (current !== request) return;
      cursor.value = undefined;
      error.value = (e as Error).message;
      loading.value = false;
      refreshing = false;
      return;
    }
    try {
      while (next && items.length < Math.min(wanted, MAX_LOADED_ENTRIES)) {
        const page = await options.fetchPage(cwd.value, next);
        if (current !== request) return;
        items = withNew(items, page.items);
        next = page.nextCursor || undefined;
      }
    } catch (e) {
      if (current === request) options.onError?.(e);
    } finally {
      if (current === request) {
        entries.value = items;
        cursor.value = next;
        loading.value = false;
        refreshing = false;
      }
    }
  }

  async function loadMore(): Promise<void> {
    if (!canLoadMore.value || loadingMore.value || loading.value || refreshing)
      return;
    const current = request;
    loadingMore.value = true;
    try {
      const page = await options.fetchPage(cwd.value, cursor.value);
      if (current !== request) return;
      const merged = withNew(entries.value, page.items);
      cursor.value = page.nextCursor || undefined;
      if (merged !== entries.value) entries.value = merged;
    } catch (e) {
      if (current === request) options.onError?.(e);
    } finally {
      loadingMore.value = false;
    }
  }

  return {
    cwd,
    entries,
    loading,
    loadingMore,
    error,
    rootLabel,
    hasMore,
    capped,
    canLoadMore,
    countLabel,
    load,
    loadMore,
  };
}
