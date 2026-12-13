import type { PluginSummary } from "../../types/projection";

// Spread across categories, in category order, so a catalogue dominated by
// one kind of protocol still offers a broad first choice.
export function quickStartPlugins(
  plugins: PluginSummary[],
  max: number,
): PluginSummary[] {
  const byCategory = new Map<string, PluginSummary[]>();
  const sorted = [...plugins].sort(
    (a, b) =>
      a.category.order - b.category.order || a.title.localeCompare(b.title),
  );
  for (const p of sorted) {
    const list = byCategory.get(p.category.key) ?? [];
    list.push(p);
    byCategory.set(p.category.key, list);
  }
  const queues = [...byCategory.values()];
  const picked: PluginSummary[] = [];
  for (let round = 0; picked.length < max; round++) {
    const next = queues.filter((q) => q.length > round).map((q) => q[round]);
    if (!next.length) break;
    picked.push(...next.slice(0, max - picked.length));
  }
  return picked;
}

// Whole rows of cols tiles, about target in all, so the grid never ends on a
// partial row; fewer plugins than one full grid fall back to the full rows
// they can fill, or to all of them when they fill none.
export function fullRowCount(
  available: number,
  cols: number,
  target: number,
): number {
  if (cols <= 1) return Math.min(available, target);
  const want = Math.ceil(target / cols) * cols;
  if (available >= want) return want;
  return Math.floor(available / cols) * cols || available;
}
