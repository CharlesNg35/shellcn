import { describe, expect, it } from "vitest";
import { chartSpan, MIN_SPAN_MS, sampleStep } from "./chartSpan";

describe("chartSpan", () => {
  const end = 10_000_000;
  const range = 300_000;

  it("uses the fixed window once the history covers the range", () => {
    expect(chartSpan(end - range - 5_000, end, range)).toEqual({
      from: end - range,
      collecting: false,
    });
  });

  it("fits the axis to a short history and flags it as collecting", () => {
    expect(chartSpan(end - 120_000, end, range)).toEqual({
      from: end - 120_000,
      collecting: true,
    });
  });

  it("keeps a minimum span for the first few samples", () => {
    expect(chartSpan(end - 4_000, end, range).from).toBe(end - MIN_SPAN_MS);
  });

  it("never shows more than the chosen range", () => {
    expect(chartSpan(end - 4_000, end, 30_000).from).toBe(end - 30_000);
  });

  it("falls back to the window with no samples", () => {
    expect(chartSpan(undefined, end, range).collecting).toBe(false);
  });

  it("counts a first sample within one sample interval of the window start as covering it", () => {
    const hour = 3_600_000;
    const rrd = Array.from(
      { length: 60 },
      (_, i) => end - hour + 31_000 + i * 60_000,
    );
    const live = [end - 2_000, end - 1_000, end];
    const x = [...rrd, ...live];
    expect(sampleStep(x)).toBe(60_000);
    expect(chartSpan(x[0], end, hour, sampleStep(x)).collecting).toBe(false);
    expect(chartSpan(x[0], end, hour).collecting).toBe(true);
    expect(chartSpan(end - hour + 61_000, end, hour, 60_000).collecting).toBe(
      true,
    );
  });

  it("has no step without two distinct samples", () => {
    expect(sampleStep([])).toBe(0);
    expect(sampleStep([5, 5])).toBe(0);
  });
});
