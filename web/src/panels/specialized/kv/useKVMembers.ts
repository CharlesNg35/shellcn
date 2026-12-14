import {
  computed,
  onScopeDispose,
  ref,
  shallowRef,
  watch,
  type Ref,
} from "vue";
import { fetchDoc, runFormAction, type ResolveContext } from "@/api/dataSource";
import type { KVMember, KVMemberPage, KVScore } from "./types";

const PAGE_SIZE = 100;
const MATCH_DELAY_MS = 250;

export interface KVMemberRoutes {
  list: string;
  write?: string;
  remove?: string;
}

export interface KVMemberEdit {
  member: string;
  value?: string;
  score?: KVScore;
}

interface Options {
  connectionId: () => string;
  ctx: () => ResolveContext;
  routes: Ref<KVMemberRoutes | null>;
  // Identifies the key; null while no collection is shown.
  keyParams: Ref<Record<string, string> | null>;
  type: Ref<string>;
  // guard asks for the typed name before a write through a privileged route,
  // throwing when the user declines.
  guard: (routeId: string) => Promise<void>;
}

// Pages through one collection and changes it a member at a time, so a value
// too large to load whole stays editable without rewriting the rest of it.
export function useKVMembers(options: Options) {
  const items = shallowRef<KVMember[]>([]);
  const total = ref(0);
  const cursor = ref("");
  const loading = ref(false);
  const loadingMore = ref(false);
  const error = ref<string | null>(null);
  const match = ref("");
  let request = 0;
  let matchTimer: ReturnType<typeof setTimeout> | undefined;
  onScopeDispose(() => clearTimeout(matchTimer));

  const hasMore = computed(() => cursor.value !== "");
  const countLabel = computed(() =>
    match.value.trim()
      ? `${items.value.length} matching`
      : `${items.value.length} of ${total.value}`,
  );

  async function fetchPage(from: string): Promise<KVMemberPage | null> {
    const routes = options.routes.value;
    const params = options.keyParams.value;
    if (!routes || !params) return null;
    const query: Record<string, string> = {
      ...params,
      count: String(PAGE_SIZE),
    };
    if (from) query.cursor = from;
    if (match.value.trim()) query.match = match.value.trim();
    // Both a failed reload and a failed "load more" show in place.
    return fetchDoc<KVMemberPage>(
      options.connectionId(),
      { routeId: routes.list, params: query },
      options.ctx(),
      { inlineErrors: true },
    );
  }

  async function reload(): Promise<void> {
    const id = ++request;
    loading.value = true;
    error.value = null;
    try {
      const page = await fetchPage("");
      if (id !== request) return;
      items.value = page?.items ?? [];
      total.value = page?.total ?? 0;
      cursor.value = page?.cursor ?? "";
    } catch (e) {
      if (id !== request) return;
      items.value = [];
      cursor.value = "";
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      if (id === request) loading.value = false;
    }
  }

  async function loadMore(): Promise<void> {
    if (!hasMore.value || loadingMore.value) return;
    const id = request;
    loadingMore.value = true;
    try {
      const page = await fetchPage(cursor.value);
      if (id !== request || !page) return;
      // SCAN may return a member twice across pages.
      const seen = new Set(items.value.map(identity));
      items.value = [
        ...items.value,
        ...page.items.filter((m) => !seen.has(identity(m))),
      ];
      total.value = page.total;
      cursor.value = page.cursor ?? "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      loadingMore.value = false;
    }
  }

  function wireBody(edit: KVMemberEdit, previous: KVMember | null) {
    const body: Record<string, unknown> = {
      type: options.type.value,
      member: edit.member,
    };
    if (edit.value !== undefined) body.value = edit.value;
    if (edit.score !== undefined) body.score = edit.score;
    if (previous) {
      if (previous.index != null) body.index = previous.index;
      body.previous = previous.member;
      if (previous.memberEncoding)
        body.previousEncoding = previous.memberEncoding;
    }
    return body;
  }

  async function save(edit: KVMemberEdit, previous: KVMember | null) {
    const routes = options.routes.value;
    const params = options.keyParams.value;
    if (!routes?.write || !params) return;
    await options.guard(routes.write);
    await runFormAction(
      options.connectionId(),
      routes.write,
      options.ctx(),
      wireBody(edit, previous),
      params,
      "PUT",
    );
    await reload();
  }

  async function remove(member: KVMember): Promise<void> {
    const routes = options.routes.value;
    const params = options.keyParams.value;
    if (!routes?.remove || !params) return;
    await options.guard(routes.remove);
    const body: Record<string, unknown> = {
      type: options.type.value,
      member: member.member,
    };
    if (member.memberEncoding) body.memberEncoding = member.memberEncoding;
    if (member.index != null) body.index = member.index;
    await runFormAction(
      options.connectionId(),
      routes.remove,
      options.ctx(),
      body,
      params,
      "POST",
    );
    // List positions shift after a delete, so a list is read again.
    if (member.index != null) {
      await reload();
      return;
    }
    items.value = items.value.filter((m) => identity(m) !== identity(member));
    total.value = Math.max(0, total.value - 1);
  }

  watch(match, () => {
    if (matchTimer) clearTimeout(matchTimer);
    matchTimer = setTimeout(() => void reload(), MATCH_DELAY_MS);
  });

  // Compared by value: a key list refresh hands over an equal key as a new
  // object, which must not wipe a member filter the user is typing.
  watch(
    () => JSON.stringify([options.keyParams.value, options.routes.value]),
    () => {
      match.value = "";
      if (options.keyParams.value && options.routes.value) void reload();
      else items.value = [];
    },
    { immediate: true },
  );

  return {
    items,
    total,
    loading,
    loadingMore,
    error,
    match,
    hasMore,
    countLabel,
    reload,
    loadMore,
    save,
    remove,
  };
}

function identity(m: KVMember): string {
  return m.index != null
    ? `#${m.index}`
    : `${m.memberEncoding ?? ""}:${m.member}`;
}
