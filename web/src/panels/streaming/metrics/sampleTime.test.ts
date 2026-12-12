import { describe, expect, it } from "vitest";
import { sampleTime } from "./sampleTime";

describe("sampleTime", () => {
  it("prefers the frame timestamp in seconds, milliseconds or ISO form", () => {
    expect(sampleTime(1_700_000_000).getTime()).toBe(1_700_000_000_000);
    expect(sampleTime(1_700_000_000_123).getTime()).toBe(1_700_000_000_123);
    expect(sampleTime("2026-01-02T03:04:05Z").toISOString()).toBe(
      "2026-01-02T03:04:05.000Z",
    );
  });

  it("falls back to the receive time, so replayed samples keep distinct times", () => {
    expect(sampleTime(undefined, 42_000).getTime()).toBe(42_000);
    expect(sampleTime("not a date", 43_000).getTime()).toBe(43_000);
  });
});
