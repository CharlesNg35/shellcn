import { ref, toValue, type MaybeRefOrGetter } from "vue";
import { fetchPage, runAction } from "@/api/dataSource";
import type { TerminalSnippetsConfig } from "@/types/projection";
import { useNotify } from "@/composables/useNotify";

export interface Snippet {
  id: string;
  name: string;
  body: string;
}

const PAGE_LIMIT = 500;

function toSnippet(row: Record<string, unknown>): Snippet | null {
  const id = row.id;
  const body = row.body;
  if (
    (typeof id !== "string" && typeof id !== "number") ||
    typeof body !== "string"
  ) {
    return null;
  }
  const name = typeof row.name === "string" && row.name ? row.name : body;
  return { id: String(id), name, body };
}

// Lists a terminal's snippets through its manifest routes and resolves one to
// the text to type: through the run route when there is one (so the use is
// permission-checked and audited), else the listed body.
export function useSnippets(
  connectionId: MaybeRefOrGetter<string>,
  config: MaybeRefOrGetter<TerminalSnippetsConfig>,
) {
  const notify = useNotify();
  const items = ref<Snippet[]>([]);
  const loading = ref(false);
  const running = ref(false);
  const error = ref<string | null>(null);
  let loaded = false;

  async function load(force = false): Promise<void> {
    if (loading.value || (loaded && !force)) {
      if (loaded && !force) void refresh();
      return;
    }
    loading.value = true;
    try {
      await refresh();
    } finally {
      loading.value = false;
    }
  }

  async function refresh(): Promise<void> {
    try {
      const page = await fetchPage<Record<string, unknown>>(
        toValue(connectionId),
        { routeId: toValue(config).listRouteId },
        {},
        { limit: PAGE_LIMIT },
      );
      items.value = page.items
        .map(toSnippet)
        .filter((s): s is Snippet => s !== null);
      error.value = null;
      loaded = true;
    } catch (e) {
      if (!loaded) error.value = (e as Error).message;
    }
  }

  async function resolve(snippet: Snippet): Promise<string | null> {
    const runRouteId = toValue(config).runRouteId;
    if (!runRouteId) return snippet.body;
    running.value = true;
    try {
      const result = await runAction(
        toValue(connectionId),
        runRouteId,
        {},
        {},
        { id: snippet.id },
      );
      return typeof result.command === "string" ? result.command : snippet.body;
    } catch (e) {
      notify.error("Snippet not run", (e as Error).message);
      return null;
    } finally {
      running.value = false;
    }
  }

  return { items, loading, running, error, load, resolve };
}
