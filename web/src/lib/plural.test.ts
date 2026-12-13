import { describe, expect, it } from "vitest";
import { countNoun } from "./plural";

describe("countNoun", () => {
  const session = { one: "session", other: "sessions" };
  it("picks the plural form by count", () => {
    expect(countNoun(1, session)).toBe("1 session");
    expect(countNoun(0, session)).toBe("0 sessions");
    expect(countNoun(3, session)).toBe("3 sessions");
  });
  it("falls back to items", () => {
    expect(countNoun(1)).toBe("1 item");
    expect(countNoun(2)).toBe("2 items");
  });
});
