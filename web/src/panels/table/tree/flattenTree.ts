import type { Row } from "@/types/projection";

// What a parent's children look like once fetched: the pages loaded so far,
// the cursor of the next one, and the fetch in flight or failed.
export interface ChildList {
  rows: Row[];
  nextCursor?: string;
  loading: boolean;
  error?: string;
}

export interface TreeItem {
  row: Row;
  // 1 for roots, as aria-level counts.
  level: number;
  setSize: number;
  posInSet: number;
  expandable: boolean;
  expanded: boolean;
  loading: boolean;
  // The id of the parent row; undefined for roots.
  parentId?: string;
  // Set on the pseudo row that fetches the parent's next page of children.
  moreOf?: string;
}

export interface FlattenOptions {
  idOf: (row: Row) => string;
  // Whether a row may have children: its has-children column, or unknown.
  expandable: (row: Row) => boolean;
  expanded: ReadonlySet<string>;
  children: ReadonlyMap<string, ChildList>;
  // The stable pseudo row standing for "load more children of parentId".
  moreRow: (parentId: string) => Row;
  // The roots have further pages, so their level's size is unknown.
  rootsPaged?: boolean;
}

// flattenTree lists the rows a tree grid shows, in order: each root, then the
// children of every expanded row, depth first. A parent whose fetch has more
// pages ends with a load-more pseudo row, which is not one of the level's
// items: it has no position, and a paged level's size is -1 (unknown), as
// ARIA allows. Cycles stop at the first repeat.
export function flattenTree(roots: Row[], opts: FlattenOptions): TreeItem[] {
  const out: TreeItem[] = [];
  const seen = new Set<string>();

  function walk(
    rows: Row[],
    level: number,
    paged: boolean,
    parentId?: string,
    more?: string,
  ) {
    const setSize = paged ? -1 : rows.length;
    rows.forEach((row, i) => {
      const id = opts.idOf(row);
      const expandable = opts.expandable(row);
      const expanded = expandable && opts.expanded.has(id) && !seen.has(id);
      const list = expanded ? opts.children.get(id) : undefined;
      out.push({
        row,
        level,
        setSize,
        posInSet: i + 1,
        expandable,
        expanded,
        loading: Boolean(list?.loading && !list.rows.length),
        parentId,
      });
      if (!expanded) return;
      seen.add(id);
      if (list?.rows.length)
        walk(
          list.rows,
          level + 1,
          Boolean(list.nextCursor),
          id,
          list.nextCursor ? id : undefined,
        );
      seen.delete(id);
    });
    if (more) {
      out.push({
        row: opts.moreRow(more),
        level,
        setSize: 0,
        posInSet: 0,
        expandable: false,
        expanded: false,
        loading: Boolean(opts.children.get(more)?.loading),
        parentId,
        moreOf: more,
      });
    }
  }

  walk(roots, 1, Boolean(opts.rootsPaged));
  return out;
}

// The index of the nearest row above `index` one level up: the parent a
// Left Arrow on a collapsed row moves to. -1 for a root.
export function parentIndex(items: readonly TreeItem[], index: number): number {
  const level = items[index]?.level ?? 1;
  for (let i = index - 1; i >= 0; i--) {
    if (items[i]!.level < level) return i;
  }
  return -1;
}
