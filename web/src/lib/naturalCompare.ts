// Natural order, as file managers and key browsers show it: item2 before
// item10, case folded. Names equal under folding fall back to code-unit order
// so the result is a total order (binary insertion relies on it).
const collator = new Intl.Collator(undefined, {
  numeric: true,
  sensitivity: "base",
});

export function naturalCompare(a: string, b: string): number {
  return collator.compare(a, b) || (a < b ? -1 : a > b ? 1 : 0);
}
