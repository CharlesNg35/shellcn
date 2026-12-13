import { computed, shallowRef, type Ref } from "vue";
import type {
  DataSource,
  Page,
  PageRequest,
  Row,
  TableTree,
} from "@/types/projection";
import { withParams } from "../controls/useTableControls";
import { flattenTree, type ChildList, type TreeItem } from "./flattenTree";

// A child fetch asks for the most rows a page may hold; a bigger family pages
// through its load-more row.
export const CHILD_PAGE_SIZE = 1000;
// A refresh refetches at most this many expanded parents; the rest collapse so
// a live table never fans out into hundreds of requests.
export const MAX_REFRESHED_PARENTS = 20;

export type FetchChildren = (
  source: DataSource,
  page: PageRequest,
) => Promise<Page<Row>>;

export interface TreeRowsOptions {
  tree: () => TableTree | null;
  source: () => DataSource | undefined;
  roots: Ref<Row[]>;
  sort: () => PageRequest["sort"];
  fetch: FetchChildren;
  // Gives a fetched row its stable grid id.
  prepare: (row: Row) => void;
  moreRow: (parentId: string) => Row;
  // Whether the roots have further pages.
  rootsPaged?: () => boolean;
  onError?: (message: string) => void;
}

// useTreeRows turns a table's root rows into the visible rows of a tree grid:
// it remembers which rows are expanded, fetches each one's children lazily
// (paged, with a load-more row) and refetches the expanded families on refresh.
export function useTreeRows(opts: TreeRowsOptions) {
  const expanded = shallowRef<ReadonlySet<string>>(new Set());
  const children = shallowRef<ReadonlyMap<string, ChildList>>(new Map());
  let generation = 0;

  const active = computed(() => Boolean(opts.tree()));

  function idOf(row: Row): string {
    const key = opts.tree()?.idKey;
    const v = key ? row[key] : undefined;
    return v == null ? "" : String(v);
  }

  function expandable(row: Row): boolean {
    const id = idOf(row);
    if (!id) return false;
    const list = children.value.get(id);
    if (list && !list.loading && !list.error && !list.rows.length) return false;
    const key = opts.tree()?.hasChildrenKey;
    return key ? Boolean(row[key]) : true;
  }

  const items = computed<TreeItem[]>(() =>
    active.value
      ? flattenTree(opts.roots.value, {
          idOf,
          expandable,
          expanded: expanded.value,
          children: children.value,
          moreRow: opts.moreRow,
          rootsPaged: opts.rootsPaged?.(),
        })
      : [],
  );

  function setList(id: string, list: ChildList | undefined): void {
    const next = new Map(children.value);
    if (list) next.set(id, list);
    else next.delete(id);
    children.value = next;
  }

  function setExpanded(id: string, on: boolean): void {
    if (expanded.value.has(id) === on) return;
    const next = new Set(expanded.value);
    if (on) next.add(id);
    else next.delete(id);
    expanded.value = next;
  }

  function childSource(id: string): DataSource | undefined {
    const param = opts.tree()?.parentParam;
    return param ? withParams(opts.source(), { [param]: id }) : undefined;
  }

  async function fetchFamily(
    id: string,
    cursor: string,
    limit: number,
  ): Promise<Page<Row>> {
    const source = childSource(id);
    if (!source) throw new Error("no source");
    const page = await opts.fetch(source, { cursor, limit, sort: opts.sort() });
    page.items.forEach(opts.prepare);
    return page;
  }

  async function loadChildren(id: string, append: boolean): Promise<void> {
    const gen = generation;
    const prior = children.value.get(id);
    if (prior?.loading) return;
    const kept = append && prior ? prior.rows : [];
    setList(id, { rows: kept, nextCursor: prior?.nextCursor, loading: true });
    try {
      const page = await fetchFamily(
        id,
        append ? (prior?.nextCursor ?? "") : "",
        CHILD_PAGE_SIZE,
      );
      if (gen !== generation) return;
      setList(id, {
        rows: [...kept, ...page.items],
        nextCursor: page.nextCursor || undefined,
        loading: false,
      });
    } catch (e) {
      if (gen !== generation) return;
      const message = (e as Error).message;
      setList(id, { rows: kept, loading: false, error: message });
      if (!append) setExpanded(id, false);
      opts.onError?.(message);
    }
  }

  function expand(row: Row): void {
    const id = idOf(row);
    if (!id || !expandable(row)) return;
    setExpanded(id, true);
    const list = children.value.get(id);
    if (!list || list.error) void loadChildren(id, false);
  }

  function collapse(row: Row): void {
    setExpanded(idOf(row), false);
  }

  function toggle(row: Row): void {
    if (expanded.value.has(idOf(row))) collapse(row);
    else expand(row);
  }

  function isExpanded(row: Row): boolean {
    return expanded.value.has(idOf(row));
  }

  function loadMore(parentId: string): void {
    void loadChildren(parentId, true);
  }

  // Expands every expandable sibling of the item at index, as `*` does in a tree.
  function expandSiblings(index: number): void {
    const item = items.value[index];
    if (!item) return;
    for (const it of items.value) {
      if (
        it.level === item.level &&
        it.parentId === item.parentId &&
        !it.moreOf
      )
        expand(it.row);
    }
  }

  // After the roots reload, refetch every expanded family that is still in
  // the tree, keeping as many rows as were loaded; a family whose parent is
  // gone, or whose fetch fails, is dropped quietly.
  async function refresh(): Promise<void> {
    if (!active.value || !expanded.value.size) return;
    const gen = generation;
    const reachable = new Set(
      items.value.filter((i) => i.expanded).map((i) => idOf(i.row)),
    );
    const ids = [...expanded.value].filter((id) => reachable.has(id));
    const keep = ids.slice(0, MAX_REFRESHED_PARENTS);
    const results = await Promise.allSettled(
      keep.map((id) => {
        const loaded = children.value.get(id)?.rows.length ?? 0;
        return fetchFamily(
          id,
          "",
          Math.min(Math.max(loaded, 1), CHILD_PAGE_SIZE),
        );
      }),
    );
    if (gen !== generation) return;
    const nextChildren = new Map<string, ChildList>();
    const nextExpanded = new Set<string>();
    results.forEach((res, i) => {
      const id = keep[i]!;
      if (res.status !== "fulfilled") return;
      nextExpanded.add(id);
      nextChildren.set(id, {
        rows: res.value.items,
        nextCursor: res.value.nextCursor || undefined,
        loading: false,
      });
    });
    children.value = nextChildren;
    expanded.value = nextExpanded;
  }

  function reset(): void {
    generation++;
    expanded.value = new Set();
    children.value = new Map();
  }

  // Rows the grid can act on beyond the roots: every fetched child.
  const childRows = computed(() => {
    const out: Row[] = [];
    for (const list of children.value.values()) out.push(...list.rows);
    return out;
  });

  return {
    active,
    items,
    childRows,
    idOf,
    expand,
    collapse,
    toggle,
    isExpanded,
    loadMore,
    expandSiblings,
    refresh,
    reset,
  };
}
