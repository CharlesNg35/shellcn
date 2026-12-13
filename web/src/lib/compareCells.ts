import { isNumericText } from "./exactNumber";

// The browser's twin of the SDK's CompareCells: cells order by kind first
// (empty < bool < number < timestamp < text), then within the kind. Numbers,
// numeric text included, compare exactly, so bigint and numeric values a
// float cannot hold still sort digit for digit.

const Rank = { Empty: 0, Bool: 1, Number: 2, Time: 3, Text: 4 } as const;
type Rank = (typeof Rank)[keyof typeof Rank];

interface Cell {
  rank: Rank;
  num: number;
  // Plain decimal text, kept to break ties between values a float rounds together.
  exact?: string;
  text: string;
}

const TIMESTAMP =
  /^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)?$/i;

function classify(v: unknown): Cell {
  if (v === null || v === undefined)
    return { rank: Rank.Empty, num: 0, text: "" };
  if (typeof v === "boolean")
    return { rank: Rank.Bool, num: v ? 1 : 0, text: "" };
  if (typeof v === "number") {
    return Number.isNaN(v)
      ? { rank: Rank.Text, num: 0, text: "nan" }
      : { rank: Rank.Number, num: v, text: "" };
  }
  if (typeof v === "bigint") {
    return { rank: Rank.Number, num: Number(v), exact: v.toString(), text: "" };
  }
  const t = (typeof v === "string" ? v : (JSON.stringify(v) ?? "")).trim();
  if (!t) return { rank: Rank.Empty, num: 0, text: "" };
  if (isNumericText(t)) {
    return {
      rank: Rank.Number,
      num: Number(t),
      exact: /e/i.test(t) ? undefined : t,
      text: "",
    };
  }
  if (TIMESTAMP.test(t)) {
    const at = Date.parse(t.length > 10 ? t.replace(" ", "T") : t);
    if (!Number.isNaN(at)) return { rank: Rank.Time, num: at, text: "" };
  }
  return { rank: Rank.Text, num: 0, text: t.toLowerCase() };
}

function decimalParts(t: string): { neg: boolean; int: string; frac: string } {
  const neg = t.startsWith("-");
  const [int = "", frac = ""] = t.replace(/^[+-]/, "").split(".");
  const i = int.replace(/^0+/, "");
  const f = frac.replace(/0+$/, "");
  return { neg: neg && Boolean(i || f), int: i, frac: f };
}

function compareDecimal(a: string, b: string): number {
  const x = decimalParts(a);
  const y = decimalParts(b);
  if (x.neg !== y.neg) return x.neg ? -1 : 1;
  let c =
    x.int.length - y.int.length || (x.int < y.int ? -1 : x.int > y.int ? 1 : 0);
  if (!c) {
    const n = Math.max(x.frac.length, y.frac.length);
    const fx = x.frac.padEnd(n, "0");
    const fy = y.frac.padEnd(n, "0");
    c = fx < fy ? -1 : fx > fy ? 1 : 0;
  }
  return x.neg ? -c : c;
}

function compare(a: Cell, b: Cell): number {
  if (a.rank !== b.rank) return a.rank - b.rank;
  switch (a.rank) {
    case Rank.Empty:
      return 0;
    case Rank.Text:
      return a.text < b.text ? -1 : a.text > b.text ? 1 : 0;
    default:
      if (a.num !== b.num) return a.num < b.num ? -1 : 1;
      // Rounding is monotone, so only values that round together need the
      // exact text to tell them apart.
      return a.exact && b.exact ? compareDecimal(a.exact, b.exact) : 0;
  }
}

export function compareCells(a: unknown, b: unknown): number {
  return compare(classify(a), classify(b));
}

export interface CellSortKey {
  index: number;
  desc: boolean;
}

// sortedOrder returns row positions ordered by each key in turn, stable for
// equal cells. Each cell is classified once, not once per comparison.
export function sortedOrder(
  rows: readonly (readonly unknown[])[],
  keys: readonly CellSortKey[],
): number[] {
  const order = rows.map((_, i) => i);
  if (!keys.length) return order;
  const cells = rows.map((r) => keys.map((k) => classify(r[k.index])));
  return order.sort((i, j) => {
    for (let k = 0; k < keys.length; k++) {
      const c = compare(cells[i]![k]!, cells[j]![k]!);
      if (c) return keys[k]!.desc ? -c : c;
    }
    return i - j;
  });
}
