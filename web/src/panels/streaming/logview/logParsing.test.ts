import { describe, expect, it } from "vitest";
import { ansiSegments, stripAnsi } from "./ansi";
import { detectLevel } from "./logLevel";
import {
  exportText,
  LINE_DISPLAY_MAX,
  parseLogLine,
  splitFrame,
  systemLine,
} from "./logLine";
import { buildMatcher, highlight } from "./logMatcher";
import { logFileName, logFileText } from "./logDownload";
import { formatLogTime } from "./logFormat";

describe("detectLevel", () => {
  it.each([
    ['{"level":"warn","msg":"slow"}', "warn"],
    ["time=1 level=error msg=boom", "error"],
    ["2026/12/12 ERROR failed to bind", "error"],
    ["[WARNING] disk almost full", "warn"],
    ["[info] ready", "info"],
    ["E1212 10:00:00.000000 1 main.go:10] crash", "error"],
    ["I1212 10:00:00.000000 1 main.go:10] ok", "info"],
    ["DEBUG cache miss", "debug"],
    ["TRACE enter", "debug"],
    ["FATAL out of memory", "error"],
    ["severity: CRITICAL", "error"],
  ])("detects %s", (line, level) => {
    expect(detectLevel(line)).toBe(level);
  });

  it("ignores a lower-case word inside a message", () => {
    expect(detectLevel("retrying after error from upstream")).toBeUndefined();
    expect(detectLevel("GET /errors 200")).toBeUndefined();
  });
});

describe("parseLogLine", () => {
  it("takes the source prefix and server timestamp off the message", () => {
    const line = parseLogLine(
      1,
      "[api/web] 2026-12-12T10:00:00.5+01:00 INFO listening",
    );
    expect(line).toMatchObject({
      source: "api/web",
      tsText: "2026-12-12T10:00:00.5+01:00",
      ts: Date.parse("2026-12-12T09:00:00.5Z"),
      text: "INFO listening",
      level: "info",
    });
    expect(exportText(line, true)).toBe(
      "[api/web] 2026-12-12T10:00:00.5+01:00 INFO listening",
    );
    expect(exportText(line, false)).toBe("[api/web] INFO listening");
  });

  it("keeps a line without a timestamp verbatim", () => {
    const line = parseLogLine(2, "plain text [not a source]");
    expect(line.ts).toBeUndefined();
    expect(line.source).toBeUndefined();
    expect(line.text).toBe("plain text [not a source]");
  });

  it("strips escape codes for search but keeps them for rendering", () => {
    const line = parseLogLine(3, "\u001b[31mERROR\u001b[0m Ünïcødé ✓");
    expect(line.text).toBe("ERROR Ünïcødé ✓");
    expect(line.body).toBe("\u001b[31mERROR\u001b[0m Ünïcødé ✓");
    expect(parseLogLine(4, "plain").body).toBeUndefined();
    expect(line.level).toBe("error");
    expect(line.ansi).toBe(true);
  });

  it("cuts a huge line for display and keeps the whole text for search and export", () => {
    const huge = `${"a".repeat(LINE_DISPLAY_MAX)}needle`;
    const line = parseLogLine(5, huge);
    expect(line.text).toHaveLength(LINE_DISPLAY_MAX);
    expect(line.full).toBe(huge);
    expect(exportText(line, false)).toBe(huge);
    expect(
      buildMatcher({
        text: "NEEDLE",
        regex: false,
        caseSensitive: false,
        levels: [],
      }).test(line),
    ).toBe(true);
  });

  it("splits frames on newlines without inventing an empty last line", () => {
    expect(splitFrame("a\nb\n")).toEqual(["a", "b"]);
    expect(splitFrame("a\r\nb")).toEqual(["a", "b"]);
    expect(splitFrame("")).toEqual([""]);
    expect(splitFrame("\n")).toEqual([""]);
  });
});

describe("ansi", () => {
  it("renders SGR colors and decorations as styled segments", () => {
    const segments = ansiSegments("\u001b[1;31mred\u001b[0m plain");
    expect(segments[0]).toMatchObject({ text: "red", bold: true });
    expect(segments[0].fgClass).toContain("text-red-600");
    expect(segments[0].fgClass).toContain("dark:text-red-400");
    expect(segments[1]).toEqual({ text: " plain" });
  });

  it("renders 256-color and true-color codes as exact colors", () => {
    const [pal, tc] = ansiSegments(
      "\u001b[38;5;196mA\u001b[0m\u001b[38;2;1;2;3mB\u001b[0m",
    );
    expect(pal).toMatchObject({ text: "A", fg: "rgb(255, 0, 0)" });
    expect(tc).toMatchObject({ text: "B", fg: "rgb(1, 2, 3)" });
  });

  it("drops non-color escape sequences", () => {
    expect(stripAnsi("\u001b[2K\u001b[1Gdone\u001b]0;title\u0007")).toBe(
      "done",
    );
  });
});

describe("buildMatcher", () => {
  const lines = [
    parseLogLine(0, "ERROR Disk full"),
    parseLogLine(1, "INFO disk ok"),
    parseLogLine(2, "nothing here"),
  ];

  it("matches plain text case-insensitively by default", () => {
    const m = buildMatcher({
      text: "DISK",
      regex: false,
      caseSensitive: false,
      levels: [],
    });
    expect(lines.filter(m.test).map((l) => l.id)).toEqual([0, 1]);
  });

  it("honours case sensitivity and regular expressions", () => {
    const cased = buildMatcher({
      text: "Disk",
      regex: false,
      caseSensitive: true,
      levels: [],
    });
    expect(lines.filter(cased.test).map((l) => l.id)).toEqual([0]);
    const re = buildMatcher({
      text: "^(ERROR|INFO) disk",
      regex: true,
      caseSensitive: false,
      levels: [],
    });
    expect(lines.filter(re.test).map((l) => l.id)).toEqual([0, 1]);
  });

  it("reports an invalid pattern and shows nothing", () => {
    const m = buildMatcher({
      text: "(",
      regex: true,
      caseSensitive: false,
      levels: [],
    });
    expect(m.error).toBeTruthy();
    expect(lines.filter(m.test)).toHaveLength(0);
  });

  it("parses a server notice as a typed viewer line, never as a source", () => {
    const line = parseLogLine(7, "\u001e[pod/c] container is waiting to start");
    expect(line).toMatchObject({
      text: "[pod/c] container is waiting to start",
      system: true,
      notice: true,
    });
    expect(line.source).toBeUndefined();
  });

  it("keeps viewer notices in every filtered view", () => {
    const m = buildMatcher({
      text: "nothing matches this",
      regex: false,
      caseSensitive: true,
      levels: ["error"],
    });
    expect(m.test(systemLine(9, "stream resumed"))).toBe(true);
  });

  it("filters by level", () => {
    const m = buildMatcher({
      text: "",
      regex: false,
      caseSensitive: false,
      levels: ["error"],
    });
    expect(m.active).toBe(true);
    expect(lines.filter(m.test).map((l) => l.id)).toEqual([0]);
  });

  it("treats regex special characters literally in plain mode", () => {
    const m = buildMatcher({
      text: "a.b",
      regex: false,
      caseSensitive: true,
      levels: [],
    });
    expect(m.test(parseLogLine(0, "a.b"))).toBe(true);
    expect(m.test(parseLogLine(1, "axb"))).toBe(false);
  });
});

describe("highlight", () => {
  it("marks matches, including across styled segments", () => {
    const out = highlight(
      [{ text: "abc", fg: "red" }, { text: "def" }],
      /cd/gi,
    );
    expect(out).toEqual([
      { text: "ab", fg: "red" },
      { text: "c", fg: "red", match: true },
      { text: "d", match: true },
      { text: "ef" },
    ]);
  });

  it("marks every match in one segment", () => {
    const out = highlight([{ text: "a-a-a" }], /a/g);
    expect(out.filter((s) => s.match)).toHaveLength(3);
    expect(out.map((s) => s.text).join("")).toBe("a-a-a");
  });

  it("returns the input untouched without a pattern or a zero-length match", () => {
    const segments = [{ text: "abc" }];
    expect(highlight(segments, null)).toBe(segments);
    expect(highlight(segments, /x*/g)).toBe(segments);
  });
});

describe("download helpers", () => {
  it("names the file after the resource and the time", () => {
    const at = new Date(2026, 11, 12, 9, 5, 7);
    expect(logFileName("my app/web 1", at)).toBe(
      "my-app-web-1-20261212-090507.log",
    );
    expect(logFileName(undefined, at)).toBe("logs-20261212-090507.log");
  });

  it("writes the shown text without escape codes", () => {
    const text = logFileText(
      [parseLogLine(0, "2026-12-12T10:00:00Z \u001b[31mERROR\u001b[0m x")],
      true,
    );
    expect(text).toBe("2026-12-12T10:00:00Z ERROR x\n");
  });
});

describe("formatLogTime", () => {
  it("shows only the time today and adds the date otherwise", () => {
    const now = new Date(2026, 11, 12, 12, 0, 0);
    const today = formatLogTime(
      new Date(2026, 11, 12, 9, 5, 7, 42).getTime(),
      now,
    );
    expect(today).toMatch(/09.05.07.042/);
    const earlier = formatLogTime(
      new Date(2026, 11, 10, 9, 5, 7).getTime(),
      now,
    );
    expect(earlier.length).toBeGreaterThan(today.length);
  });
});

describe("buildMatcher sources", () => {
  it("keeps only the chosen sources, and notices from the viewer", () => {
    const m = buildMatcher({
      text: "",
      regex: false,
      caseSensitive: false,
      levels: [],
      sources: ["web-1"],
    });
    expect(m.active).toBe(true);
    expect(m.test({ id: 1, text: "a", ansi: false, source: "web-1" })).toBe(
      true,
    );
    expect(m.test({ id: 2, text: "b", ansi: false, source: "web-2" })).toBe(
      false,
    );
    expect(m.test({ id: 3, text: "c", ansi: false })).toBe(false);
    expect(m.test({ id: 4, text: "gap", ansi: false, system: true })).toBe(
      true,
    );
  });
});
