import { describe, expect, it, vi } from "vitest";
import { nextTick, ref } from "vue";
import type { DataSource, Page, PageRequest, Row } from "@/types/projection";
import { useTreeRows, MAX_REFRESHED_PARENTS } from "./useTreeRows";

type Fetch = (s: DataSource, p: PageRequest) => Promise<Page<Row>>;

function setup(
  fetch: Fetch,
  tree = { idKey: "pid", hasChildrenKey: "kids", parentParam: "parent" },
) {
  const roots = ref<Row[]>([
    { pid: 1, kids: true },
    { pid: 2, kids: false },
  ]);
  const onError = vi.fn();
  const t = useTreeRows({
    tree: () => tree,
    source: () => ({ routeId: "x.procs", params: { tree: "1" } }),
    roots,
    sort: () => [{ field: "cpu", desc: true }],
    fetch: vi.fn(fetch),
    prepare: () => {},
    moreRow: (id) => ({ more: id }),
    onError,
  });
  return { t, roots, onError };
}

const page = (items: Row[], nextCursor = ""): Page<Row> => ({
  items,
  nextCursor,
});
const flush = () => new Promise((r) => setTimeout(r));

describe("useTreeRows", () => {
  it("fetches a row's children once, with the parent param and the sort", async () => {
    const fetch = vi.fn<Fetch>(async () => page([{ pid: 10, kids: false }]));
    const { t } = setup(fetch);
    t.expand(t.items.value[0]!.row);
    await flush();
    expect(fetch).toHaveBeenCalledWith(
      { routeId: "x.procs", params: { tree: "1", parent: "1" } },
      { cursor: "", limit: 1000, sort: [{ field: "cpu", desc: true }] },
    );
    expect(t.items.value.map((i) => [i.row.pid, i.level])).toEqual([
      [1, 1],
      [10, 2],
      [2, 1],
    ]);
    t.collapse(t.items.value[0]!.row);
    t.expand(t.items.value[0]!.row);
    await flush();
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("does not expand a row its source says has no children", () => {
    const fetch = vi.fn<Fetch>();
    const { t } = setup(fetch);
    t.expand(t.items.value[1]!.row);
    expect(fetch).not.toHaveBeenCalled();
    expect(t.items.value[1]!.expandable).toBe(false);
  });

  it("turns an expanded row with no children into a leaf", async () => {
    const { t } = setup(async () => page([]));
    t.expand(t.items.value[0]!.row);
    await flush();
    expect(t.items.value[0]).toMatchObject({
      expandable: false,
      expanded: false,
    });
  });

  it("collapses and reports a failed fetch", async () => {
    const { t, onError } = setup(async () => {
      throw new Error("boom");
    });
    t.expand(t.items.value[0]!.row);
    await flush();
    expect(onError).toHaveBeenCalledWith("boom");
    expect(t.items.value[0]!.expanded).toBe(false);
  });

  it("appends the next page through the load-more row", async () => {
    const fetch = vi
      .fn<Fetch>()
      .mockResolvedValueOnce(page([{ pid: 10 }], "1"))
      .mockResolvedValueOnce(page([{ pid: 11 }]));
    const { t } = setup(fetch);
    t.expand(t.items.value[0]!.row);
    await flush();
    expect(t.items.value.map((i) => i.moreOf ?? i.row.pid)).toEqual([
      1,
      10,
      "1",
      2,
    ]);
    t.loadMore("1");
    await flush();
    expect(fetch.mock.calls[1]![1].cursor).toBe("1");
    expect(t.items.value.map((i) => i.moreOf ?? i.row.pid)).toEqual([
      1, 10, 11, 2,
    ]);
  });

  it("refetches expanded families on refresh and drops the ones that fail", async () => {
    let failing = false;
    const fetch = vi.fn<Fetch>(async (s) => {
      if (failing && s.params?.parent === "10") throw new Error("gone");
      if (s.params?.parent === "1") return page([{ pid: 10, kids: true }]);
      return page([{ pid: 100, kids: false }]);
    });
    const { t } = setup(fetch);
    t.expand(t.items.value[0]!.row);
    await flush();
    t.expand(t.items.value[1]!.row);
    await flush();
    expect(t.items.value.map((i) => i.row.pid)).toEqual([1, 10, 100, 2]);
    failing = true;
    await t.refresh();
    expect(t.items.value.map((i) => i.row.pid)).toEqual([1, 10, 2]);
    expect(t.isExpanded({ pid: 10 })).toBe(false);
  });

  it("forgets families whose parent left the roots", async () => {
    const fetch = vi.fn<Fetch>(async () => page([{ pid: 10 }]));
    const { t, roots } = setup(fetch);
    t.expand(t.items.value[0]!.row);
    await flush();
    roots.value = [{ pid: 2, kids: false }];
    await nextTick();
    fetch.mockClear();
    await t.refresh();
    expect(fetch).not.toHaveBeenCalled();
    expect(t.isExpanded({ pid: 1 })).toBe(false);
  });

  it("caps how many families a refresh refetches", async () => {
    const fetch = vi.fn<Fetch>(async () => page([{ pid: 9999 }]));
    const { t, roots } = setup(fetch);
    roots.value = Array.from({ length: MAX_REFRESHED_PARENTS + 5 }, (_, i) => ({
      pid: i + 1,
      kids: true,
    }));
    for (const it of [...t.items.value]) t.expand(it.row);
    await flush();
    fetch.mockClear();
    await t.refresh();
    expect(fetch).toHaveBeenCalledTimes(MAX_REFRESHED_PARENTS);
    expect(t.items.value.filter((i) => i.expanded)).toHaveLength(
      MAX_REFRESHED_PARENTS,
    );
  });

  it("expands every sibling with *", async () => {
    const { t, roots } = setup(async () => page([{ pid: 99 }]));
    roots.value = [
      { pid: 1, kids: true },
      { pid: 2, kids: true },
    ];
    t.expandSiblings(0);
    await flush();
    expect(t.items.value.filter((i) => i.expanded)).toHaveLength(2);
  });

  it("starts over on reset and ignores fetches from before it", async () => {
    let resolve: (p: Page<Row>) => void = () => {};
    const { t } = setup(() => new Promise((r) => (resolve = r)));
    t.expand(t.items.value[0]!.row);
    t.reset();
    resolve(page([{ pid: 10 }]));
    await flush();
    expect(t.items.value.map((i) => i.row.pid)).toEqual([1, 2]);
  });
});
