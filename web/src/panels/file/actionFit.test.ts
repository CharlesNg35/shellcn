import { describe, expect, it } from "vitest";
import { inlineCount } from "./actionFit";

const base = { fixed: 300, more: 80, gap: 8, widths: [130, 80, 80, 170] };

describe("inlineCount", () => {
  it("keeps every action when they all fit", () => {
    expect(inlineCount({ ...base, room: 1000 })).toBe(4);
  });

  it("folds from the end, leaving room for More", () => {
    // 300 + 138 + 88 = 526, plus More (88) = 614.
    expect(inlineCount({ ...base, room: 620 })).toBe(2);
    expect(inlineCount({ ...base, room: 600 })).toBe(1);
  });

  it("folds everything when even one action and More do not fit", () => {
    expect(inlineCount({ ...base, room: 400 })).toBe(0);
  });
});
