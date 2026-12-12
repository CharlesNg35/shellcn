import { beforeEach, describe, expect, it } from "vitest";
import { clearGraphPositions, graphPositionsKey } from "./graphPositions";
import { resetSession } from "./session";

describe("graph positions storage", () => {
  beforeEach(() => {
    localStorage.clear();
    localStorage.setItem(graphPositionsKey("c1", "r", "a"), "{}");
    localStorage.setItem(graphPositionsKey("c1", "r", "b"), "{}");
    localStorage.setItem(graphPositionsKey("c12", "r", "a"), "{}");
    localStorage.setItem("other", "keep");
  });

  it("clears one connection's saved layouts", () => {
    clearGraphPositions("c1");
    expect(localStorage.getItem(graphPositionsKey("c1", "r", "a"))).toBeNull();
    expect(localStorage.getItem(graphPositionsKey("c1", "r", "b"))).toBeNull();
    expect(localStorage.getItem(graphPositionsKey("c12", "r", "a"))).toBe("{}");
    expect(localStorage.getItem("other")).toBe("keep");
  });

  it("clears every saved layout on logout", () => {
    resetSession();
    expect(localStorage.getItem(graphPositionsKey("c12", "r", "a"))).toBeNull();
    expect(localStorage.getItem("other")).toBe("keep");
  });
});
