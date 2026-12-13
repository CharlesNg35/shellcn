import { describe, expect, it } from "vitest";
import { logJson, looksLikeJson } from "./logJson";
import { jsonTokens } from "./jsonTokens";

describe("logJson", () => {
  it("reads a JSON line or the object a line ends with", () => {
    expect(logJson('{"level":"warn","n":3}')).toEqual({ level: "warn", n: 3 });
    expect(logJson('request done {"ms":12}')).toEqual({ ms: 12 });
    expect(logJson("[1,2]")).toEqual([1, 2]);
  });

  it("ignores text that only looks structured", () => {
    expect(logJson("plain line")).toBeNull();
    expect(logJson("set {a} to {b")).toBeNull();
    expect(logJson('"just a string"')).toBeNull();
    expect(looksLikeJson("ok")).toBe(false);
    expect(looksLikeJson('x {"a":1}')).toBe(true);
    expect(looksLikeJson("{oops not json}")).toBe(false);
  });
});

describe("jsonTokens", () => {
  it("colours keys apart from string values and keeps the text intact", () => {
    const pretty = JSON.stringify({ msg: "a:b", n: -1.5, ok: true }, null, 2);
    const tokens = jsonTokens(pretty);
    expect(tokens.map((t) => t.text).join("")).toBe(pretty);
    const key = tokens.find((t) => t.text === '"msg"');
    const value = tokens.find((t) => t.text === '"a:b"');
    expect(key?.class).not.toBe(value?.class);
    expect(tokens.find((t) => t.text === "-1.5")?.class).toBeTruthy();
    expect(tokens.find((t) => t.text === "true")?.class).toBeTruthy();
  });
});
