import { describe, expect, it } from "vitest";
import { takeCursor } from "./logCursor";

describe("takeCursor", () => {
  it("leaves a frame without cursor lines as it is", () => {
    expect(takeCursor("a\nb\n")).toEqual({ frame: "a\nb\n" });
  });

  it("drops cursor lines and keeps the newest cursor", () => {
    expect(takeCursor("a\n\u001d12\nb\n\u001d13-x\n")).toEqual({
      frame: "a\nb\n",
      cursor: "13-x",
    });
  });

  it("ignores a cursor mark inside a line and an empty cursor", () => {
    expect(takeCursor("a \u001d1\n\u001d\n")).toEqual({
      frame: "a \u001d1\n",
      cursor: undefined,
    });
  });
});
