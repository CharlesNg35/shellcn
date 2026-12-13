import { onScopeDispose, ref, shallowRef } from "vue";
import { apiFetch } from "@/api/client";
import { routeURL } from "@/api/dataSource";
import type { FileSearchResult } from "@/types/projection";
import type { FileRoutes } from "./useFileRoutes";

export interface FileSearchOptions {
  connectionId: () => string;
  routes: FileRoutes;
}

export const SEARCH_LIMIT_TEXT: Record<
  NonNullable<FileSearchResult["reason"]>,
  string
> = {
  results: "Showing the first matches only. Narrow the search to see the rest.",
  folders: "Stopped after scanning the maximum number of folders.",
  depth: "Deeper folders were not searched.",
  time: "The search ran out of time before it finished.",
};

// Recursive name search under a folder, run by the backend with its own depth,
// count and time limits. Starting a new search or leaving cancels the old one.
export function useFileSearch(options: FileSearchOptions) {
  const { routes } = options;
  const term = ref("");
  const root = ref("");
  const active = ref(false);
  const running = ref(false);
  const error = ref<string | null>(null);
  const result = shallowRef<FileSearchResult | null>(null);
  let controller: AbortController | null = null;

  function abort(): void {
    controller?.abort();
    controller = null;
  }

  async function run(q: string, dir: string): Promise<void> {
    const routeId = routes.search.value;
    const query = q.trim();
    if (!routeId || !query) return;
    abort();
    const current = new AbortController();
    controller = current;
    term.value = query;
    root.value = dir;
    active.value = true;
    running.value = true;
    error.value = null;
    result.value = null;
    try {
      const url = routeURL(options.connectionId(), routeId, routes.ctx.value, {
        ...routes.params(dir),
        q: query,
      });
      const res = await apiFetch(url, { signal: current.signal });
      const body = (await res.json()) as FileSearchResult;
      if (controller !== current) return;
      result.value = { ...body, items: body.items ?? [] };
    } catch (e) {
      if (current.signal.aborted) return;
      error.value = (e as Error).message;
    } finally {
      if (controller === current) {
        running.value = false;
        controller = null;
      }
    }
  }

  function cancel(): void {
    if (!running.value) return;
    abort();
    running.value = false;
  }

  function close(): void {
    abort();
    active.value = false;
    running.value = false;
    result.value = null;
    error.value = null;
  }

  onScopeDispose(abort);

  return { term, root, active, running, error, result, run, cancel, close };
}

// relativeTo shows where a match sits under the searched folder.
export function relativeTo(root: string, path: string): string {
  const base = root === "/" ? "/" : `${root.replace(/\/+$/, "")}/`;
  return path.startsWith(base) ? path.slice(base.length) : path;
}
