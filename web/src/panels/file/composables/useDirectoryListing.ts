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

export function useDirectoryListing(options: DirectoryListingOptions) {
  const cwd = ref(options.initialPath);
  const entries = shallowRef<FileEntry[]>([]);
  const loading = ref(false);
  const loadingMore = ref(false);
  const cursor = ref<string | undefined>(undefined);
  const error = ref<string | null>(null);
  const rootLabel = ref<string | undefined>(undefined);
  let request = 0;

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
  // user's filter, selection or open preview.
  async function load(path: string, keepState = false): Promise<void> {
    const current = ++request;
    loading.value = !keepState;
    error.value = null;
    cursor.value = undefined;
    if (!keepState) options.onReset?.();
    try {
      const page = await options.fetchPage(path);
      if (current !== request) return;
      entries.value = page.items;
      cursor.value = page.nextCursor || undefined;
      cwd.value = resolvedListPath(path, page);
      rootLabel.value = page.rootLabel || undefined;
    } catch (e) {
      if (current !== request) return;
      error.value = (e as Error).message;
    } finally {
      if (current === request) loading.value = false;
    }
  }

  async function loadMore(): Promise<void> {
    if (!canLoadMore.value || loadingMore.value || loading.value) return;
    const current = request;
    loadingMore.value = true;
    try {
      const page = await options.fetchPage(cwd.value, cursor.value);
      if (current !== request) return;
      const seen = new Set(entries.value.map((e) => e.path));
      const added = page.items.filter((e) => !seen.has(e.path));
      cursor.value = page.nextCursor || undefined;
      if (added.length)
        entries.value = entries.value.concat(
          added.slice(0, MAX_LOADED_ENTRIES - entries.value.length),
        );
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
