import { describe, expect, it } from "vitest";
import type { Column, Row } from "@/types/projection";
import {
  cellCopyText,
  cellText,
  formatRelativeTime,
  inferColumnType,
  isNumericColumn,
  structuredPreview,
} from "./cellFormat";
import {
  describeFilter,
  filterOpsFor,
  valueFilter,
} from "../filters/filterOps";

const text: Column = { key: "v", label: "V" };

describe("cellFormat", () => {
  it("reads a moment-old time as just now, then as a compact age", () => {
    const now = Date.parse("2026-01-01T00:01:00Z");
    expect(formatRelativeTime("2026-01-01T00:00:58Z", now)).toBe("just now");
    expect(formatRelativeTime("2026-01-01T00:00:30Z", now)).toBe("30s");
    expect(formatRelativeTime("2026-01-01T00:00:00Z", now)).toBe("1m");
  });

  it("rounds percents and keeps plain numbers exact and ungrouped", () => {
    const pct: Column = { key: "v", label: "V", type: "percent" };
    expect(cellText({ v: 3.3112582781456954 } as Row, pct, 0)).toBe("3.3%");
    expect(cellText({ v: 3.3 } as Row, { ...pct, precision: 2 }, 0)).toBe(
      "3.30%",
    );
    const num: Column = { key: "v", label: "V", type: "number" };
    expect(cellText({ v: 1234567.125 } as Row, num, 0)).toBe("1234567.125");
    expect(cellText({ v: 1234.5 } as Row, { ...num, precision: 2 }, 0)).toBe(
      "1234.50",
    );
  });

  it("keeps NULL, empty and missing distinct", () => {
    const nullable: Column = { ...text, nullable: true };
    expect(cellText({ v: null } as Row, nullable, 0)).toBe("NULL");
    expect(cellText({ v: "" } as Row, nullable, 0)).toBe("");
    expect(cellText({} as Row, text, 0)).toBe("—");
  });

  it("previews documents on one line, Compass style", () => {
    expect(structuredPreview({ a: 1, b: { c: 2 }, d: [1, 2] })).toBe(
      "{a: 1, b: {…}, d: [2]}",
    );
    expect(structuredPreview(["x", { y: 1 }])).toBe('["x", {…}]');
  });

  it("copies raw values, not display text", () => {
    expect(cellCopyText(null)).toBe("");
    expect(cellCopyText({ a: 1 })).toBe('{"a":1}');
    expect(cellCopyText(12.5)).toBe("12.5");
  });

  it("infers numeric and timestamp columns from values", () => {
    const rows = [
      { n: 1, t: "2024-01-01T10:00:00Z", s: "x" },
      { n: 2.5, t: "2024-02-01T10:00:00Z", s: "y" },
    ] as Row[];
    expect(inferColumnType(rows, "n")).toBe("number");
    expect(inferColumnType(rows, "t")).toBe("datetime");
    expect(inferColumnType(rows, "s")).toBeUndefined();
    expect(isNumericColumn({ key: "n", label: "", type: "bytes" })).toBe(true);
  });
});

describe("filterOps", () => {
  it("offers operators by column type unless the manifest narrows them", () => {
    expect(filterOpsFor({ key: "n", label: "", type: "number" })).toContain(
      "gt",
    );
    expect(filterOpsFor(text)).toContain("contains");
    expect(filterOpsFor({ ...text, filterOps: ["eq"] })).toEqual(["eq"]);
  });

  it("builds value filters, null-aware", () => {
    expect(valueFilter(text, "x")).toEqual({
      field: "v",
      op: "eq",
      value: "x",
    });
    expect(valueFilter(text, null, true)).toEqual({
      field: "v",
      op: "notnull",
    });
    expect(describeFilter({ field: "v", op: "null" }, "V")).toBe("V is empty");
  });

  it("reads a list column as its items joined, for filters, copy and search", () => {
    const col: Column = { key: "v", label: "V", type: "list" };
    expect(cellText({ v: ["a", 2, "", null, "c"] }, col, 0)).toBe("a, 2, c");
    expect(cellText({ v: "one" }, col, 0)).toBe("one");
    expect(cellText({ v: [] }, col, 0)).toBe("—");
    expect(cellText({ v: [{ k: 1 }] }, col, 0)).toBe("[{…}]");
  });
});
