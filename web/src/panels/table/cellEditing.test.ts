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

  it("shows zoned timestamps with an explicit offset", () => {
    const text = formatDateTimeCell("2026-03-29 01:30:00+00");
    expect(text).toMatch(/GMT|UTC|[+-]\d/);
    expect(text).not.toBe("2026-03-29 01:30:00+00");
    expect(formatDateTimeCell("2026-03-29T01:30:00Z", "utc")).toContain(
      "01:30:00",
    );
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
