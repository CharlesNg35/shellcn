import { describe, expect, it } from "vitest";
import { SeriesBuffer, withGaps } from "./seriesBuffer";

describe("SeriesBuffer", () => {
  it("keeps series aligned with gaps and windows by time", () => {
    const buffer = new SeriesBuffer(["a", "b"], { maxPoints: 3 });
    expect(buffer.push(1000, { a: 1 })).toBe(true);
    expect(buffer.push(1000, { a: 9 })).toBe(false);
    buffer.push(2000, { a: 2, b: 20 });
    buffer.push(3000, { b: Number.NaN });
    buffer.push(4000, { a: 4, b: 40 });
    expect(buffer.latest).toBe(4000);
    expect(buffer.window(0)).toEqual({
      x: [2000, 3000, 4000],
      y: { a: [2, null, 4], b: [20, null, 40] },
    });
    expect(buffer.window(3500).x).toEqual([3000, 4000]);
  });

  it("merges a history that arrives after live samples", () => {
    const buffer = new SeriesBuffer(["cpu"]);
    buffer.push(5000, { cpu: 5 });
    buffer.push(6000, { cpu: 6 });
    buffer.merge([
      { ts: 1000, values: { cpu: 1 } },
      { ts: 3000, values: { cpu: 3 } },
      { ts: 5000, values: { cpu: 99 } },
    ]);
    buffer.push(2000, { cpu: 2 });
    expect(buffer.window(0)).toEqual({
      x: [1000, 2000, 3000, 5000, 6000],
      y: { cpu: [1, 2, 3, 5, 6] },
    });
  });

  it("drops samples older than the retention", () => {
    const buffer = new SeriesBuffer(["cpu"], { retentionMs: 2000 });
    for (let ts = 1000; ts <= 6000; ts += 1000) buffer.push(ts, { cpu: ts });
    expect(buffer.window(0).x).toEqual([4000, 5000, 6000]);
  });
});

describe("withGaps", () => {
  it("breaks the line where samples stop for much longer than usual", () => {
    const data = {
      x: [0, 1000, 2000, 3000, 60_000, 61_000],
      y: { cpu: [1, 2, 3, 4, 5, 6] },
    };
    const out = withGaps(data);
    expect(out.x).toEqual([0, 1000, 2000, 3000, 4000, 60_000, 61_000]);
    expect(out.y.cpu).toEqual([1, 2, 3, 4, null, 5, 6]);
  });

  it("leaves evenly sampled data alone", () => {
    const data = { x: [0, 1000, 2000, 3000], y: { cpu: [1, 2, 3, 4] } };
    expect(withGaps(data)).toBe(data);
  });
});
