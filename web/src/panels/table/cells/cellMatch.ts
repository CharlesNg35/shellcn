import { escapeRegExp } from "@/lib/textMatch";
import { FilterOp, type ColumnFilter } from "@/types/projection";

export type CellMatcher = (columnKey: string) => RegExp | null;

// The pattern of one column filter as it would match the cell's text, or null
// for ops that select rather than match text (ranges, empty, negations).
function filterPattern(f: ColumnFilter): string | null {
  const value = f.value?.trim();
  if (!value) return null;
  const v = escapeRegExp(value);
  switch (f.op) {
    case FilterOp.Contains:
      return v;
    case FilterOp.Starts:
      return `^${v}`;
    case FilterOp.Ends:
      return `${v}$`;
    case FilterOp.Eq:
      return `^${v}$`;
    default:
      return null;
  }
}

// cellMatcher marks where the rows on screen match what narrowed them: the
// search term in any column, and each column filter in its own column. Case is
// ignored, as the search box ignores it.
export function cellMatcher(
  search: string,
  where: readonly ColumnFilter[],
): CellMatcher {
  const term = search.trim();
  const shared = term ? [escapeRegExp(term)] : [];
  const byColumn = new Map<string, string[]>();
  for (const f of where) {
    const p = filterPattern(f);
    if (p) byColumn.set(f.field, [...(byColumn.get(f.field) ?? []), p]);
  }
  if (!shared.length && !byColumn.size) return () => null;
  const cache = new Map<string, RegExp | null>();
  return (key) => {
    let re = cache.get(key);
    if (re === undefined) {
      const parts = [...shared, ...(byColumn.get(key) ?? [])];
      re = parts.length ? new RegExp(parts.join("|"), "gi") : null;
      cache.set(key, re);
    }
    return re;
  };
}
