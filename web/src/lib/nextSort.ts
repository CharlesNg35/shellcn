// nextSort is the one header-click sort machine: a click cycles a column
// ascending → descending → unsorted, replacing the sort; with Ctrl/Cmd
// (multi) the column joins, flips or leaves the current sort and the other
// keys keep their order.
export function nextSort<T extends { desc?: boolean }>(
  keys: readonly T[],
  isColumn: (key: T) => boolean,
  make: (desc: boolean) => T,
  multi: boolean,
): T[] {
  const cur = keys.find(isColumn);
  const next = !cur ? make(false) : !cur.desc ? make(true) : null;
  if (!multi) return next ? [next] : [];
  if (!cur) return [...keys, next!];
  return keys.flatMap((k) => (isColumn(k) ? (next ? [next] : []) : [k]));
}
