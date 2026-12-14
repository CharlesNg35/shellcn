import { ref, watch, type Ref } from "vue";
import { watchDebounced } from "@vueuse/core";
import {
  clearHistory,
  createSaved,
  deleteHistory,
  deleteSaved,
  listHistory,
  listSaved,
  recordHistory,
  updateSaved,
  type QueryHistoryItem,
  type RecordQueryRun,
  type SavedQuery,
} from "@/api/queryHistory";

const PAGE = 50;

// useQueryHistory backs a console's history and saved-query lists. Lists load
// only while the drawer is open; recording a run never blocks the editor and
// a failure to record is silent, since the run itself succeeded.
// The server keeps queries up to 256 KiB; a larger one is not worth a
// request that can only be refused.
export const MAX_HISTORY_QUERY_BYTES = 256 * 1024;

export function fitsHistory(query: string): boolean {
  return new TextEncoder().encode(query).length <= MAX_HISTORY_QUERY_BYTES;
}

export function useQueryHistory(connectionId: string, open: Ref<boolean>) {
  const search = ref("");
  const onlyHere = ref(false);
  const history = ref<QueryHistoryItem[]>([]);
  const hasMore = ref(false);
  const saved = ref<SavedQuery[]>([]);
  const loading = ref(false);
  const error = ref<string | null>(null);
  let scope = "";
  let request = 0;

  function setScope(next: string): void {
    scope = next;
  }

  async function refresh(): Promise<void> {
    const run = ++request;
    loading.value = true;
    error.value = null;
    try {
      // The drawer shows a failed refresh in place with Retry.
      const [page, savedList] = await Promise.all([
        listHistory(
          connectionId,
          {
            q: search.value,
            scope: onlyHere.value ? scope : undefined,
            limit: PAGE,
          },
          { inlineErrors: true },
        ),
        listSaved(connectionId, search.value, { inlineErrors: true }),
      ]);
      if (run !== request) return;
      history.value = page.items;
      hasMore.value = page.hasMore;
      saved.value = savedList;
    } catch (e) {
      if (run === request) error.value = (e as Error).message;
    } finally {
      if (run === request) loading.value = false;
    }
  }

  // A failed page keeps the rows already shown and goes to onError, which
  // tells the user; the app-wide toast stays out of it.
  async function loadMore(onError: (e: Error) => void): Promise<void> {
    const last = history.value.at(-1);
    if (!last || !hasMore.value) return;
    const run = request;
    try {
      const page = await listHistory(
        connectionId,
        {
          q: search.value,
          scope: onlyHere.value ? scope : undefined,
          limit: PAGE,
          before: last.id,
        },
        { inlineErrors: true },
      );
      if (run !== request) return;
      history.value = [...history.value, ...page.items];
      hasMore.value = page.hasMore;
    } catch (e) {
      if (run === request) onError(e as Error);
    }
  }

  async function record(run: Omit<RecordQueryRun, "scope">): Promise<void> {
    if (!run.query.trim() || !fitsHistory(run.query)) return;
    try {
      const item = await recordHistory(connectionId, { ...run, scope });
      if (open.value) {
        history.value = [
          item,
          ...history.value.filter((h) => h.id !== item.id),
        ];
      }
    } catch {
      /* history is best effort */
    }
  }

  async function remove(item: QueryHistoryItem): Promise<void> {
    await deleteHistory(connectionId, item.id);
    history.value = history.value.filter((h) => h.id !== item.id);
  }

  async function clear(): Promise<void> {
    await clearHistory(connectionId);
    history.value = [];
    hasMore.value = false;
  }

  async function save(name: string, query: string): Promise<SavedQuery> {
    const item = await createSaved(connectionId, { name, query, scope });
    saved.value = [...saved.value, item].sort((a, b) =>
      a.name.localeCompare(b.name),
    );
    return item;
  }

  async function overwrite(item: SavedQuery, query: string): Promise<void> {
    const next = await updateSaved(connectionId, item.id, {
      name: item.name,
      scope: item.scope,
      query,
    });
    saved.value = saved.value.map((s) => (s.id === next.id ? next : s));
  }

  async function unsave(item: SavedQuery): Promise<void> {
    await deleteSaved(connectionId, item.id);
    saved.value = saved.value.filter((s) => s.id !== item.id);
  }

  watch(open, (next) => {
    if (next) void refresh();
  });
  watchDebounced([search, onlyHere], () => open.value && void refresh(), {
    debounce: 200,
  });

  return {
    search,
    onlyHere,
    history,
    hasMore,
    saved,
    loading,
    error,
    setScope,
    refresh,
    loadMore,
    record,
    remove,
    clear,
    save,
    overwrite,
    unsave,
  };
}

export type QueryHistory = ReturnType<typeof useQueryHistory>;
