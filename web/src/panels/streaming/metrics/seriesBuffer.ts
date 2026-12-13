export interface SeriesSample {
  ts: number;
  values: Record<string, unknown>;
}

// Columns of one time window: shared timestamps and one value column per key,
// the shape uPlot draws from.
export interface SeriesWindow {
  x: number[];
  y: Record<string, (number | null)[]>;
}

export interface SeriesBufferOptions {
  retentionMs?: number;
  maxPoints?: number;
}

function valueOf(v: unknown): number | null {
  return typeof v === "number" && Number.isFinite(v) ? v : null;
}

function lowerBound(xs: number[], at: number): number {
  let lo = 0;
  let hi = xs.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (xs[mid] < at) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

// Time-ordered samples for a fixed set of keys. Every sample adds one point to
// every key (null where the frame lacked it), so series stay aligned and a
// missing value draws as a gap. Samples may arrive out of order (a backfill
// after live frames); a repeated timestamp keeps the first sample.
export class SeriesBuffer {
  private xs: number[] = [];
  private cols = new Map<string, (number | null)[]>();
  private readonly keys: readonly string[];
  private readonly retentionMs: number;
  private readonly maxPoints: number;

  constructor(keys: readonly string[], opts: SeriesBufferOptions = {}) {
    this.keys = keys;
    this.retentionMs = opts.retentionMs ?? 3_600_000;
    this.maxPoints = opts.maxPoints ?? 7200;
    for (const key of keys) this.cols.set(key, []);
  }

  get latest(): number | null {
    return this.xs.length ? this.xs[this.xs.length - 1] : null;
  }

  get size(): number {
    return this.xs.length;
  }

  push(ts: number, values: Record<string, unknown>): boolean {
    const n = this.xs.length;
    const at = n && ts <= this.xs[n - 1] ? lowerBound(this.xs, ts) : n;
    if (this.xs[at] === ts) return false;
    this.xs.splice(at, 0, ts);
    for (const key of this.keys) {
      this.cols.get(key)!.splice(at, 0, valueOf(values[key]));
    }
    this.trim();
    return true;
  }

  // Adds many samples at once in one sort, for history replays.
  merge(samples: SeriesSample[]): void {
    if (!samples.length) return;
    const rows: { ts: number; vals: (number | null)[] }[] = this.xs.map(
      (ts, i) => ({ ts, vals: this.keys.map((k) => this.cols.get(k)![i]) }),
    );
    for (const s of samples) {
      rows.push({ ts: s.ts, vals: this.keys.map((k) => valueOf(s.values[k])) });
    }
    rows.sort((a, b) => a.ts - b.ts);
    this.xs = [];
    for (const key of this.keys) this.cols.set(key, []);
    for (const row of rows) {
      if (this.xs[this.xs.length - 1] === row.ts) continue;
      this.xs.push(row.ts);
      this.keys.forEach((k, i) => this.cols.get(k)!.push(row.vals[i]));
    }
    this.trim();
  }

  private trim(): void {
    const newest = this.xs[this.xs.length - 1];
    let drop = lowerBound(this.xs, newest - this.retentionMs);
    drop = Math.max(drop, this.xs.length - this.maxPoints);
    if (drop <= 0) return;
    this.xs.splice(0, drop);
    for (const col of this.cols.values()) col.splice(0, drop);
  }

  // Samples from `from` on, plus one before it so lines enter from the edge.
  window(from: number): SeriesWindow {
    const start = Math.max(0, lowerBound(this.xs, from) - 1);
    const y: Record<string, (number | null)[]> = {};
    for (const key of this.keys) y[key] = this.cols.get(key)!.slice(start);
    return { x: this.xs.slice(start), y };
  }
}

// A step longer than this many typical sampling intervals is a gap.
const GAP_FACTOR = 3;

// The window with a null row inserted in every stretch much longer than the
// typical sampling interval, so a chart breaks the line there instead of
// drawing a straight segment across time with no samples.
export function withGaps(data: SeriesWindow): SeriesWindow {
  const { x } = data;
  if (x.length < 3) return data;
  const steps = x
    .slice(1)
    .map((t, i) => t - x[i])
    .sort((a, b) => a - b);
  const typical = steps[steps.length >> 1];
  if (!(typical > 0)) return data;
  const limit = typical * GAP_FACTOR;
  const breaks: number[] = [];
  for (let i = 1; i < x.length; i++)
    if (x[i] - x[i - 1] > limit) breaks.push(i);
  if (!breaks.length) return data;
  const keys = Object.keys(data.y);
  const out: SeriesWindow = { x: [], y: {} };
  for (const key of keys) out.y[key] = [];
  let b = 0;
  for (let i = 0; i < x.length; i++) {
    if (breaks[b] === i) {
      out.x.push(x[i - 1] + typical);
      for (const key of keys) out.y[key].push(null);
      b += 1;
    }
    out.x.push(x[i]);
    for (const key of keys) out.y[key].push(data.y[key][i]);
  }
  return out;
}
