import type { Column as ColumnSpec } from "@/types/projection";

export type TimeZoneMode = "local" | "utc";

const ZONED =
  /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?)(Z|[+-]\d{2}(?::?\d{2})?(?::?\d{2})?)$/i;

const formatters = new Map<TimeZoneMode, Intl.DateTimeFormat>();

function formatter(mode: TimeZoneMode): Intl.DateTimeFormat {
  let f = formatters.get(mode);
  if (!f) {
    f = new Intl.DateTimeFormat(undefined, {
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
      hourCycle: "h23",
      timeZoneName: "shortOffset",
      ...(mode === "utc" ? { timeZone: "UTC" } : {}),
    });
    formatters.set(mode, f);
  }
  return f;
}

function isoOffset(zone: string): string {
  if (/^z$/i.test(zone)) return "Z";
  const digits = zone.slice(1).replace(/:/g, "");
  return `${zone[0]}${digits.slice(0, 2)}:${digits.slice(2, 4) || "00"}`;
}

// Dates and timestamps without a zone are calendar values: converting them
// through the browser's zone shifts them, so they are shown as sent. Only a
// value carrying an offset names an instant, and it is shown with an explicit
// offset so the reader knows which zone the digits are in.
export function formatDateTimeCell(
  value: string,
  mode: TimeZoneMode = "local",
): string {
  const match = ZONED.exec(value.trim());
  if (!match) return value;
  const at = new Date(`${match[1]}T${match[2]}${isoOffset(match[3])}`);
  if (Number.isNaN(at.getTime())) return value;
  return formatter(mode).format(at);
}

// Data-grid columns declare nullability; there NULL is a value of its own and
// must not look like an empty string or a missing field.
export function nullCellText(col: ColumnSpec): string {
  return col.nullable === undefined ? "—" : "NULL";
}

export function isSqlNull(col: ColumnSpec, value: unknown): boolean {
  return value === null && col.nullable !== undefined;
}
