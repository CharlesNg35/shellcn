import { describe, expect, it } from "vitest";
import { utf8Length } from "./utf8";

describe("utf8Length", () => {
  it("matches what an encoder writes", () => {
    const encoder = new TextEncoder();
    for (const text of [
      "",
      "ls -la\r\n",
      "café",
      "日本語",
      "a😀b",
      "\u{1F600}\u{1F601}",
      "x\uD800y",
    ])
      expect(utf8Length(text)).toBe(encoder.encode(text).length);
  });

  it("stops counting once it reaches stopAt", () => {
    expect(utf8Length("a".repeat(100), 10)).toBe(10);
    expect(utf8Length("日本語", 4)).toBe(6);
    expect(utf8Length("ab", 10)).toBe(2);
  });
});
