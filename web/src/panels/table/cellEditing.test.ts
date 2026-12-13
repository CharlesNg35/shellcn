import { describe, expect, it } from "vitest";
import { ColumnEditor, ColumnType } from "@/types/projection";
import type { Column } from "@/types/projection";
import {
  coerceCellValue,
  defaultColumnEditor,
  defaultColumnType,
} from "./cellEditing";
import { formatDateTimeCell, nullCellText } from "./cellDisplay";
import { usePreferencesState } from "@/stores/preferences";

const col = (editor: Column["editor"], nullable = true): Column => ({
  key: "v",
  label: "v",
  editor,
  editable: true,
  nullable,
});

describe("coerceCellValue", () => {
  it("keeps an untouched NULL toggle as NULL", () => {
    expect(coerceCellValue(col(ColumnEditor.Toggle), null, null)).toBeNull();
    expect(coerceCellValue(col(ColumnEditor.Toggle), null, false)).toBe(false);
    expect(coerceCellValue(col(ColumnEditor.Toggle), null, true)).toBe(true);
  });

  it("keeps an empty string distinct from NULL in text cells", () => {
    expect(coerceCellValue(col(ColumnEditor.Text), "x", "")).toBe("");
    expect(coerceCellValue(col(ColumnEditor.Text), "x", null)).toBeNull();
    expect(coerceCellValue(col(ColumnEditor.Text, false), "x", null)).toBe("x");
  });

  it("keeps numbers JavaScript cannot hold exactly as strings", () => {
    const number = col(ColumnEditor.Number);
    expect(coerceCellValue(number, "1", "9007199254740993")).toBe(
      "9007199254740993",
    );
    expect(coerceCellValue(number, "1", "12345678901234567890.0123")).toBe(
      "12345678901234567890.0123",
    );
    expect(coerceCellValue(number, "1", " 42 ")).toBe(42);
    expect(coerceCellValue(number, 1, "1.5")).toBe(1.5);
    expect(coerceCellValue(number, 1, "")).toBeNull();
    expect(coerceCellValue(number, 7, "abc")).toBe(7);
  });
});

describe("column type families", () => {
  it("maps exact families instead of substrings", () => {
    expect(defaultColumnType("interval")).toBeUndefined();
    expect(defaultColumnType("point")).toBeUndefined();
    expect(defaultColumnType("int4range")).toBeUndefined();
    expect(defaultColumnType("time")).toBeUndefined();
    expect(defaultColumnType("bigint unsigned")).toBe(ColumnType.Number);
    expect(defaultColumnType("numeric(12,2)")).toBe(ColumnType.Number);
    expect(defaultColumnType("timestamp with time zone")).toBe(
      ColumnType.DateTime,
    );
    expect(defaultColumnType("date")).toBe(ColumnType.DateTime);
    expect(defaultColumnType("number")).toBe(ColumnType.Number);
    expect(defaultColumnEditor("interval")).toBe(ColumnEditor.Text);
    expect(defaultColumnEditor("integer[]")).toBe(ColumnEditor.Text);
    expect(defaultColumnEditor("double precision")).toBe(ColumnEditor.Number);
    expect(defaultColumnEditor("jsonb")).toBe(ColumnEditor.Json);
    expect(defaultColumnEditor("boolean")).toBe(ColumnEditor.Toggle);
  });
});

describe("formatDateTimeCell", () => {
  it("shows dates and naive timestamps verbatim", () => {
    expect(formatDateTimeCell("2024-03-01")).toBe("2024-03-01");
    expect(formatDateTimeCell("2024-03-01 10:11:12.5")).toBe(
      "2024-03-01 10:11:12.5",
    );
    expect(formatDateTimeCell("infinity")).toBe("infinity");
  });

  it("names no zone for the reader's own, an explicit offset for a chosen one", () => {
    const text = formatDateTimeCell("2026-03-29 01:30:00+00");
    expect(text).not.toMatch(/GMT|[+-]\d{2}:?\d{2}$/);
    expect(text).not.toBe("2026-03-29 01:30:00+00");
    const utc = formatDateTimeCell("2026-03-29T01:30:00Z", { timeZone: "utc" });
    expect(utc).toContain("01:30:00");
    expect(utc).toMatch(/GMT|UTC/);
  });

  it("reads recent instants as relative and older ones as a short date", () => {
    const now = Date.parse("2026-12-13T12:00:00Z");
    expect(formatDateTimeCell("2026-12-13T10:00:00Z", { now })).toBe(
      "2 hours ago",
    );
    const thisYear = formatDateTimeCell("2026-03-04T09:15:00Z", {
      now,
      timeZone: "utc",
    });
    expect(thisYear).toMatch(/Mar/);
    expect(thisYear).toContain("09:15");
    expect(thisYear).not.toMatch(/2026|:00 /);
    const older = formatDateTimeCell("2024-03-04T09:15:00Z", { now });
    expect(older).toMatch(/2024/);
    expect(older).not.toContain(":");
  });

  it("uses the time zone chosen in Preferences", () => {
    const prefs = usePreferencesState();
    prefs.update({ timeZone: "utc" });
    expect(formatDateTimeCell("2026-03-29T01:30:00+02:00")).toContain(
      "23:30:00",
    );
    prefs.update({ timeZone: "Asia/Tokyo" });
    expect(formatDateTimeCell("2026-03-29T01:30:00+02:00")).toContain(
      "08:30:00",
    );
    prefs.reset();
  });
});

describe("nullCellText", () => {
  it("renders NULL only for nullable data columns", () => {
    expect(nullCellText({ key: "a", label: "a", nullable: true })).toBe("NULL");
    expect(nullCellText({ key: "a", label: "a", nullable: false })).toBe(
      "NULL",
    );
    expect(nullCellText({ key: "a", label: "a" })).toBe("—");
  });
});
