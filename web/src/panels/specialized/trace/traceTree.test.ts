import { describe, expect, it } from "vitest";
import {
  buildTraceTree,
  filterRows,
  spanStart,
  visibleTreeRows,
  type TraceSpan,
} from "./traceTree";
import { formatSpanMs } from "./traceFormat";

function span(
  id: string,
  parentId?: string,
  startMs = 0,
  durationMs = 1,
): TraceSpan {
  return { id, parentId, name: id, startMs, durationMs };
}

const names = (rows: { span: TraceSpan }[]) => rows.map((r) => r.span.id);

describe("buildTraceTree", () => {
  it("orders children depth-first by start time", () => {
    const tree = buildTraceTree([
      span("b", "root", 20),
      span("root", undefined, 0, 100),
      span("a", "root", 10),
      span("a1", "a", 11),
    ]);
    expect(names(tree.rows)).toEqual(["root", "a", "a1", "b"]);
    expect(tree.rows.map((r) => r.depth)).toEqual([0, 1, 2, 1]);
    expect(tree.rows[0].childCount).toBe(2);
    expect(tree.rows[1].childCount).toBe(1);
    expect(tree.start).toBe(0);
    expect(tree.end).toBe(100);
  });

  it("handles 150k spans without a RangeError", () => {
    const spans: TraceSpan[] = [span("root", undefined, 0, 10)];
    for (let i = 1; i < 150_000; i++) {
      spans.push(span(`s${i}`, "root", i, 2));
    }
    const tree = buildTraceTree(spans);
    expect(tree.rows).toHaveLength(150_000);
    expect(tree.end).toBe(150_001);
    expect(tree.rows[0].childCount).toBe(149_999);
  });

  it("walks a 20k-deep chain without overflowing the stack", () => {
    const spans: TraceSpan[] = [span("s0")];
    for (let i = 1; i < 20_000; i++) spans.push(span(`s${i}`, `s${i - 1}`, i));
    const tree = buildTraceTree(spans);
    expect(tree.rows).toHaveLength(20_000);
    expect(tree.rows[19_999].depth).toBe(19_999);
  });

  it("keeps self-parented spans as roots", () => {
    const tree = buildTraceTree([span("a", "a"), span("b", "a", 1)]);
    expect(names(tree.rows)).toEqual(["a", "b"]);
    expect(tree.rows[0].link).toBe("cycle");
    expect(tree.rows[1].depth).toBe(1);
  });

  it("breaks parent cycles instead of dropping their spans", () => {
    const tree = buildTraceTree([
      span("root"),
      span("x", "y", 1),
      span("y", "z", 2),
      span("z", "x", 3),
    ]);
    expect(tree.rows).toHaveLength(4);
    expect(new Set(names(tree.rows))).toEqual(new Set(["root", "x", "y", "z"]));
    const cycleRoot = tree.rows.find((r) => r.link === "cycle");
    expect(cycleRoot?.depth).toBe(0);
  });

  it("promotes spans with a missing parent to orphan roots", () => {
    const tree = buildTraceTree([span("root"), span("lost", "gone", 5)]);
    expect(names(tree.rows)).toEqual(["root", "lost"]);
    expect(tree.rows[1].link).toBe("orphan");
    expect(tree.rows[1].depth).toBe(0);
  });

  it("emits duplicate ids once each with unique keys", () => {
    const tree = buildTraceTree([span("a"), span("a", undefined, 1)]);
    expect(tree.rows).toHaveLength(2);
    expect(new Set(tree.rows.map((r) => r.key)).size).toBe(2);
  });

  it("tolerates bad timings", () => {
    const tree = buildTraceTree([
      { id: "a", name: "a", durationMs: Number.NaN, startTime: "not a date" },
      { id: "b", name: "b", durationMs: -5, startTime: 3 },
    ]);
    expect(tree.rows.map((r) => r.duration)).toEqual([0, 0]);
    expect(tree.rows.every((r) => Number.isFinite(r.offset))).toBe(true);
  });

  it("returns an empty tree for no spans", () => {
    expect(buildTraceTree([])).toEqual({ rows: [], start: 0, end: 1 });
  });
});

describe("visibleTreeRows", () => {
  it("hides the subtree of a collapsed span", () => {
    const tree = buildTraceTree([
      span("root"),
      span("a", "root", 1),
      span("a1", "a", 2),
      span("b", "root", 3),
    ]);
    const a = tree.rows.find((r) => r.span.id === "a")!;
    expect(names(visibleTreeRows(tree.rows, new Set([a.key])))).toEqual([
      "root",
      "a",
      "b",
    ]);
    expect(names(visibleTreeRows(tree.rows, new Set()))).toHaveLength(4);
  });
});

describe("filterRows", () => {
  it("matches name, service and status", () => {
    const tree = buildTraceTree([
      { ...span("root"), service: "api" },
      { ...span("db", "root"), status: "error" },
    ]);
    const service = (r: { span: TraceSpan }) => String(r.span.service ?? "");
    expect(names(filterRows(tree.rows, "API", service))).toEqual(["root"]);
    expect(names(filterRows(tree.rows, "error", service))).toEqual(["db"]);
  });
});

describe("format helpers", () => {
  it("parses ISO start times", () => {
    expect(
      spanStart({
        id: "a",
        name: "a",
        durationMs: 1,
        startTime: "1970-01-01T00:00:01Z",
      }),
    ).toBe(1000);
  });

  it("formats durations by magnitude", () => {
    expect(formatSpanMs(0.25)).toBe("250 µs");
    expect(formatSpanMs(12.34)).toBe("12.3 ms");
    expect(formatSpanMs(1500)).toBe("1.50 s");
    expect(formatSpanMs(90_000)).toBe("1.5 min");
  });
});
