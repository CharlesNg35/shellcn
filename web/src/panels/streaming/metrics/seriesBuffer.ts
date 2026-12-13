import { RingBuffer } from "@/lib/ringBuffer";

export interface SeriesPoint {
  x: number;
  y: number | null;
}

export interface ChartSeries {
  label: string;
  unit?: string;
  data: SeriesPoint[];
  warnAt?: number;
  criticalAt?: number;
}

// Every sample appends one point to every series, with a null where the frame
// lacked that key. Series therefore stay aligned on the same timestamps, and a
// missing value draws as a gap instead of a stale value or a shifted line.
export class SeriesBuffer {
  private rings = new Map<string, RingBuffer<SeriesPoint>>();
  private lastTs = -Infinity;

  private readonly keys: readonly string[];
  readonly capacity: number;

  constructor(keys: readonly string[], capacity: number) {
    this.keys = keys;
    this.capacity = capacity;
    for (const key of keys) this.rings.set(key, new RingBuffer(capacity));
  }

  push(ts: number, values: Record<string, unknown>): boolean {
    // Replays and reconnects can resend a sample; time must only move forward.
    if (ts <= this.lastTs) return false;
    this.lastTs = ts;
    for (const key of this.keys) {
      const v = values[key];
      this.rings.get(key)!.push({
        x: ts,
        y: typeof v === "number" && Number.isFinite(v) ? v : null,
      });
    }
    return true;
  }

  get latest(): number | null {
    return Number.isFinite(this.lastTs) ? this.lastTs : null;
  }

  window(key: string, from: number): SeriesPoint[] {
    const points = this.rings.get(key)?.toArray() ?? [];
    let lo = 0;
    let hi = points.length;
    while (lo < hi) {
      const mid = (lo + hi) >>> 1;
      if (points[mid].x < from) lo = mid + 1;
      else hi = mid;
    }
    // Keep one point before the window so the line enters from the edge.
    return points.slice(Math.max(0, lo - 1));
  }
}
