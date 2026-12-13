import { describe, expect, it } from "vitest";
import {
  buildUrl,
  displayBody,
  formatBytes,
  languageForContentType,
  newRow,
  normalizeHeaders,
  parseQuery,
  syncParamsFromUrl,
  toCurl,
} from "./httpRequestModel";

describe("query params", () => {
  it("parses and decodes the query string", () => {
    expect(
      parseQuery("https://x.io/a?q=hello%20world&flag&b=1+2#frag"),
    ).toEqual([
      { key: "q", value: "hello world" },
      { key: "flag", value: "" },
      { key: "b", value: "1 2" },
    ]);
    expect(parseQuery("/plain")).toEqual([]);
    expect(parseQuery("/bad?x=%E0%A4%A")).toEqual([
      { key: "x", value: "%E0%A4%A" },
    ]);
  });

  it("rebuilds the URL from enabled params and keeps the fragment", () => {
    const rows = [
      newRow("q", "a b"),
      newRow("off", "1", false),
      newRow("path", "/x:y"),
      newRow("", "ignored"),
    ];
    expect(buildUrl("https://x.io/s?old=1#top", rows)).toBe(
      "https://x.io/s?q=a%20b&path=/x:y#top",
    );
    expect(buildUrl("/s?old=1", [])).toBe("/s");
  });

  it("round-trips URL and params", () => {
    const url = "/search?q=caf%C3%A9&page=2";
    const rows = syncParamsFromUrl(url, []);
    expect(rows.map((r) => [r.key, r.value])).toEqual([
      ["q", "café"],
      ["page", "2"],
    ]);
    expect(buildUrl(url, rows)).toBe(url);
  });

  it("keeps row identity and disabled rows when the URL is retyped", () => {
    const first = syncParamsFromUrl("/s?a=1&b=2", []);
    const disabled = newRow("debug", "1", false);
    const next = syncParamsFromUrl("/s?a=1&b=3", [...first, disabled]);
    expect(next[0].id).toBe(first[0].id);
    expect(next[1].id).not.toBe(first[1].id);
    expect(next[2]).toBe(disabled);
  });
});

describe("response helpers", () => {
  it("normalizes header maps and lists", () => {
    expect(normalizeHeaders({ "content-type": "text/plain" })).toEqual([
      { key: "content-type", value: "text/plain" },
    ]);
    expect(normalizeHeaders([{ key: "a", value: "1" }])).toEqual([
      { key: "a", value: "1" },
    ]);
    expect(normalizeHeaders(undefined)).toEqual([]);
  });

  it("pretty-prints JSON bodies under the cap", () => {
    const out = displayBody('{"a":1}', "application/json", 100);
    expect(out).toEqual({ text: '{\n  "a": 1\n}', bytes: 7, truncated: false });
    expect(displayBody({ a: 1 }, "", 100).text).toBe('{\n  "a": 1\n}');
    expect(displayBody("{oops", "application/json", 100).text).toBe("{oops");
    expect(displayBody(null, "", 100).text).toBe("");
  });

  it("truncates oversized bodies without parsing them", () => {
    const big = `[${"1,".repeat(3 * 1024 * 1024)}1]`;
    const out = displayBody(big, "application/json", 2 * 1024 * 1024);
    expect(out.truncated).toBe(true);
    expect(out.text).toHaveLength(2 * 1024 * 1024);
    expect(out.bytes).toBe(big.length);
  });

  it("counts UTF-8 bytes", () => {
    expect(displayBody("é", "", 10).bytes).toBe(2);
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(2048)).toBe("2.0 KiB");
    expect(formatBytes(3 * 1024 * 1024)).toBe("3.0 MiB");
  });

  it("picks an editor language", () => {
    expect(languageForContentType("application/json; charset=utf-8", "")).toBe(
      "json",
    );
    expect(languageForContentType("", " [1]")).toBe("json");
    expect(languageForContentType("text/html", "")).toBe("html");
    expect(languageForContentType("application/octet-stream", "{")).toBe(
      "plaintext",
    );
  });
});

describe("toCurl", () => {
  it("quotes method, headers and body for a POSIX shell", () => {
    const curl = toCurl({
      method: "POST",
      url: "https://x.io/a?q=1",
      headers: [
        newRow("Content-Type", "application/json"),
        newRow("X-Off", "1", false),
      ],
      body: `{"name":"o'brien"}`,
    });
    expect(curl).toBe(
      `curl -X POST 'https://x.io/a?q=1' -H 'Content-Type: application/json' --data-raw '{"name":"o'\\''brien"}'`,
    );
  });

  it("omits the body for GET", () => {
    expect(
      toCurl({ method: "GET", url: "/h", headers: [], body: "ignored" }),
    ).toBe("curl '/h'");
  });
});
