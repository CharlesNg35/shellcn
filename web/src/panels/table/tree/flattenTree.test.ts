import { describe, expect, it } from "vitest";
import type { Row } from "@/types/projection";
import { flattenTree, parentIndex, type ChildList } from "./flattenTree";

const r = (id: number, kids = false): Row => ({ id, kids });
const more = new Map<string, Row>();
function opts(expanded: string[], children: Record<string, ChildList>) {
  return {
    idOf: (row: Row) => String(row.id),
    expandable: (row: Row) => Boolean(row.kids),
    expanded: new Set(expanded),
    children: new Map(Object.entries(children)),
    moreRow: (id: string) => {
      if (!more.has(id)) more.set(id, { more: id });
      return more.get(id)!;
    },
  };
}
const list = (rows: Row[], nextCursor?: string): ChildList => ({
  rows,
  nextCursor,
  loading: false,
});

describe("flattenTree", () => {
  it("lists roots alone while nothing is expanded", () => {
    const items = flattenTree([r(1, true), r(2)], opts([], {}));
    expect(
      items.map((i) => [i.row.id, i.level, i.posInSet, i.setSize]),
    ).toEqual([
      [1, 1, 1, 2],
      [2, 1, 2, 2],
    ]);
    expect(items[0]).toMatchObject({ expandable: true, expanded: false });
    expect(items[1]).toMatchObject({ expandable: false, expanded: false });
  });

  it("puts an expanded row's children under it, depth first", () => {
    const items = flattenTree(
      [r(1, true), r(2)],
      opts(["1", "10"], {
        "1": list([r(10, true), r(11)]),
        "10": list([r(100)]),
      }),
    );
    expect(items.map((i) => [i.row.id, i.level, i.parentId])).toEqual([
      [1, 1, undefined],
      [10, 2, "1"],
      [100, 3, "10"],
      [11, 2, "1"],
      [2, 1, undefined],
    ]);
    expect(items[1]).toMatchObject({ posInSet: 1, setSize: 2 });
  });

  it("hides the subtree of a collapsed row even when its children are cached", () => {
    const items = flattenTree(
      [r(1, true)],
      opts(["10"], { "1": list([r(10, true)]), "10": list([r(100)]) }),
    );
    expect(items.map((i) => i.row.id)).toEqual([1]);
  });

  it("marks an expanded row loading until its first page arrives", () => {
    const items = flattenTree(
      [r(1, true)],
      opts(["1"], { "1": { rows: [], loading: true } }),
    );
    expect(items).toHaveLength(1);
    expect(items[0]).toMatchObject({ expanded: true, loading: true });
  });

  it("ends a parent with more pages with one stable load-more row", () => {
    const o = opts(["1"], { "1": list([r(10), r(11)], "2") });
    const items = flattenTree([r(1, true)], o);
    expect(items.map((i) => i.moreOf)).toEqual([
      undefined,
      undefined,
      undefined,
      "1",
    ]);
    // A paged level's size is unknown, and the load-more row is not an item.
    expect(items[1]).toMatchObject({ level: 2, posInSet: 1, setSize: -1 });
    expect(items[3]).toMatchObject({ level: 2, posInSet: 0, setSize: 0 });
    expect(flattenTree([r(1, true)], o)[3]!.row).toBe(items[3]!.row);
  });

  it("gives paged roots an unknown size", () => {
    const items = flattenTree([r(1), r(2)], {
      ...opts([], {}),
      rootsPaged: true,
    });
    expect(items.map((i) => i.setSize)).toEqual([-1, -1]);
    expect(flattenTree([r(1), r(2)], opts([], {}))[0]!.setSize).toBe(2);
  });

  it("stops at a cycle instead of recursing forever", () => {
    const items = flattenTree(
      [r(1, true)],
      opts(["1"], { "1": list([r(1, true)]) }),
    );
    expect(items.map((i) => [i.row.id, i.expanded])).toEqual([
      [1, true],
      [1, false],
    ]);
  });

  it("finds the parent row a Left Arrow moves to", () => {
    const items = flattenTree(
      [r(1, true), r(2)],
      opts(["1"], { "1": list([r(10), r(11)]) }),
    );
    expect(parentIndex(items, 2)).toBe(0);
    expect(parentIndex(items, 0)).toBe(-1);
    expect(parentIndex(items, 3)).toBe(-1);
  });
});
