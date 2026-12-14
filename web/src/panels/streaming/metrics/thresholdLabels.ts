import { formatMetricText, type ThresholdLevel } from "./units";

type LineLevel = Exclude<ThresholdLevel, "ok">;

export interface ThresholdSpec {
  level: LineLevel;
  value: number;
  // Set when the threshold is a share of a sample field (a limit).
  percent?: number;
}

const LEVEL_NAMES: Record<LineLevel, string> = {
  warn: "Warning",
  critical: "Critical",
};

// thresholdText says what a threshold line means: its level, its value and,
// for one relative to a limit, the share it is. `owner` names the series when
// the chart shows others, so the line is never read as theirs.
export function thresholdText(
  spec: ThresholdSpec,
  unit: string | undefined,
  owner?: string,
): string {
  const level = owner
    ? `${owner} ${LEVEL_NAMES[spec.level].toLowerCase()}`
    : LEVEL_NAMES[spec.level];
  const value = formatMetricText(spec.value, unit);
  const share =
    spec.percent !== undefined
      ? ` (${trimPercent(spec.percent)}% of limit)`
      : "";
  return `${level}, ${value}${share}`;
}

// usageOfLimit reads a value against its limit, as "57.7 MiB of 64 MiB (90%)".
export function usageOfLimit(
  value: number | null,
  limit: number,
  unit: string | undefined,
): string {
  const of = formatMetricText(limit, unit);
  if (value === null) return `${formatMetricText(null, unit)} of ${of}`;
  const pct = trimPercent((value / limit) * 100);
  return `${formatMetricText(value, unit)} of ${of} (${pct}%)`;
}

function trimPercent(p: number): string {
  return p >= 10 ? String(Math.round(p)) : p.toFixed(1).replace(/\.0$/, "");
}

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Plot {
  left: number;
  top: number;
  width: number;
  height: number;
}

// placeLabel puts a label of the given size next to the horizontal line at
// `lineY`: above it at the right end first, then below it, then the same at
// the left end. `cost` scores what a spot would cover (0 for nothing); the
// cheapest spot wins, the earlier one on a tie, so a crowded chart still gets
// the least bad place rather than the first.
export function placeLabel(
  lineY: number,
  size: { w: number; h: number },
  plot: Plot,
  gap: number,
  cost: (box: Box) => number,
): Box {
  const right = plot.left + plot.width - gap - size.w;
  const left = plot.left + gap;
  const above = lineY - gap - size.h;
  const below = lineY + gap;
  let best: Box = { x: right, y: above, ...size };
  let bestCost = Infinity;
  for (const x of [right, left]) {
    for (const y of [above, below]) {
      if (y < plot.top || y + size.h > plot.top + plot.height) continue;
      const box = { x, y, ...size };
      const c = cost(box);
      if (c < bestCost) {
        best = box;
        bestCost = c;
        if (c === 0) return best;
      }
    }
  }
  return best;
}

export function overlaps(a: Box, b: Box): boolean {
  return (
    a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
  );
}

// seriesCrosses tells whether a series, given as canvas points sorted by x,
// covers the box. The segments entering and leaving the box's x span count
// too, so a steep line between two samples still blocks it. `pad` widens the
// box by the drawn dots' radius; a filled series also covers everything below
// its line.
export function seriesCrosses(
  xs: ArrayLike<number>,
  ys: ArrayLike<number | null>,
  box: Box,
  options: { pad?: number; filled?: boolean } = {},
): boolean {
  const pad = options.pad ?? 0;
  const x0 = box.x - pad;
  const x1 = box.x + box.w + pad;
  let lo = Infinity;
  let hi = -Infinity;
  let prev: number | null = null;
  const take = (y: number) => {
    lo = Math.min(lo, y);
    hi = Math.max(hi, y);
  };
  for (let i = 0; i < xs.length; i++) {
    const y = ys[i];
    const x = xs[i];
    if (x < x0) {
      prev = y;
      continue;
    }
    // A point past the box only matters as the end of a segment into it.
    if (x > x1) {
      if (y !== null && (prev !== null || lo !== Infinity)) {
        if (prev !== null) take(prev);
        take(y);
      }
      break;
    }
    if (prev !== null) take(prev);
    prev = null;
    if (y !== null) take(y);
  }
  if (options.filled && lo !== Infinity) hi = Infinity;
  return lo - pad <= box.y + box.h && hi + pad >= box.y;
}
