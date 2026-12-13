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
});
