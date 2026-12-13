import { describe, expect, it } from "vitest";
import { fitCount } from "./actionFit";

describe("fitCount", () => {
  it("shows everything when it all fits", () => {
    expect(fitCount([80, 80, 80], 256, 40, 8)).toBe(3);
  });

  it("keeps room for the overflow button once something is left out", () => {
    expect(fitCount([80, 80, 80], 255, 40, 8)).toBe(2);
    expect(fitCount([80, 80, 80], 215, 40, 8)).toBe(1);
  });

  it("leaves only the overflow button when nothing else fits", () => {
    expect(fitCount([200, 80], 100, 40, 8)).toBe(0);
  });
});
