import { describe, expect, it } from "vitest";
import {
  formatMetric,
  formatMetricText,
  formatCompact,
  thresholdLevel,
} from "./units";

describe("metric units", () => {
  it.each([
    [1536, "bytes", "1.5 KiB"],
    [2048, "B/s", "2.0 KiB/s"],
    [3_093_695, "seconds", "35d 19h"],
    [42.26, "%", "42.3%"],
    [12_345, "ops/s", "12.3k ops/s"],
    [0.25, "cores", "0.25 cores"],
    [null, "bytes", "—"],
  ])("formats %s %s as %s", (value, unit, text) => {
    expect(formatMetricText(value, unit)).toBe(text);
  });

  it("never renders negative byte quantities", () => {
    expect(formatMetric(-5, "bytes").value).toBe("0 B");
  });

  it("compacts large plain numbers", () => {
    expect(formatCompact(2_500_000)).toBe("2.5M");
    expect(formatCompact(999)).toBe("999");
  });

  it("classifies values against thresholds", () => {
    expect(thresholdLevel(50, 80, 95)).toBe("ok");
    expect(thresholdLevel(80, 80, 95)).toBe("warn");
    expect(thresholdLevel(99, 80, 95)).toBe("critical");
    expect(thresholdLevel(99)).toBe("ok");
    expect(thresholdLevel(null, 1, 2)).toBe("ok");
  });

  it("grades a low value as the bad one when lower is worse", () => {
    expect(thresholdLevel(50, 20, 5, true)).toBe("ok");
    expect(thresholdLevel(20, 20, 5, true)).toBe("warn");
    expect(thresholdLevel(3, 20, 5, true)).toBe("critical");
    expect(thresholdLevel(99, 20, 5, true)).toBe("ok");
    expect(thresholdLevel(3, 20, undefined, true)).toBe("warn");
    expect(thresholdLevel(0, 10, 0, true)).toBe("critical");
    expect(thresholdLevel(1, 10, 0, true)).toBe("warn");
    expect(thresholdLevel(0, 0)).toBe("warn");
  });
});
