import { describe, expect, it } from "vitest";
import {
  sentence,
  formatBytes,
  formatDurationMs,
  formatDurationSeconds,
  formatNumber,
  formatPercent,
  formatRate,
} from "./format";

describe("format", () => {
  it("formats sizes in binary units", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(2048)).toBe("2.0 KiB");
    expect(formatBytes(3 * 1024 ** 3)).toBe("3.0 GiB");
    expect(formatBytes(undefined)).toBe("—");
    expect(formatRate(1536)).toBe("1.5 KiB/s");
  });

  it("keeps the two most significant duration units", () => {
    expect(formatDurationSeconds(3_093_695)).toBe("35d 19h");
    expect(formatDurationSeconds(65)).toBe("1m 5s");
    expect(formatDurationMs(65_400)).toBe("1m 5s");
  });

  it("groups counts and rounds fractions", () => {
    expect(formatNumber(1234567)).toBe("1,234,567");
    expect(formatNumber(2.718281828)).toBe("2.72");
    expect(formatNumber(5, { precision: 2 })).toBe("5.00");
    expect(formatNumber(0.30000000000000004, { grouping: false })).toBe("0.3");
    expect(formatPercent(3.3112582781456954)).toBe("3.3%");
    expect(formatPercent(3.3112, 2)).toBe("3.31%");
  });
});

describe("sentence", () => {
  it("capitalises the first letter of a trimmed fragment", () => {
    expect(sentence("  keep the first line ")).toBe("Keep the first line");
    expect(sentence("")).toBe("");
    expect(sentence(null)).toBe("");
  });
});
