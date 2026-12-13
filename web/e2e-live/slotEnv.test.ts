import { describe, expect, it } from "vitest";
import { liveSlot } from "./slotEnv";

describe("live slot", () => {
  it("refuses to run without a slot instead of defaulting to slot 0", () => {
    expect(() => liveSlot(undefined)).toThrow(/LIVE_SLOT is not set/);
    expect(() => liveSlot("")).toThrow(/LIVE_SLOT is not set/);
  });

  it("rejects a value that is not a slot number", () => {
    expect(() => liveSlot("five")).toThrow(/not a slot number/);
    expect(() => liveSlot("-1")).toThrow(/not a slot number/);
  });

  it("reads a slot", () => {
    expect(liveSlot("5")).toBe(5);
    expect(liveSlot("0")).toBe(0);
  });
});
