export interface ActionFit {
  // Room in the row, less its padding.
  room: number;
  // What always stays: the controls before and after the actions.
  fixed: number;
  // Each action's width, in row order.
  widths: number[];
  // The "More" button that holds whatever does not fit.
  more: number;
  gap: number;
}

// How many leading actions fit in the row beside the fixed controls; the rest
// fold into "More", which then takes room of its own.
export function inlineCount(fit: ActionFit): number {
  const n = fit.widths.length;
  let used = fit.fixed;
  const take: number[] = [];
  for (const w of fit.widths) {
    used += w + fit.gap;
    take.push(used);
  }
  if (n === 0 || (take[n - 1] ?? 0) <= fit.room) return n;
  for (let k = n - 1; k >= 0; k--) {
    const before = k === 0 ? fit.fixed : (take[k - 1] ?? 0);
    if (before + fit.more + fit.gap <= fit.room) return k;
  }
  return 0;
}
