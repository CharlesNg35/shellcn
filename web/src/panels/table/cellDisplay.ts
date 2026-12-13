import { relativeTime } from "../shared/timeFormat";
import { usePreferencesState } from "@/stores/preferences";
import type { Column as ColumnSpec } from "@/types/projection";
import { zoneOption } from "@/utils/datetime";

const ZONED =
  /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?)(Z|[+-]\d{2}(?::?\d{2})?(?::?\d{2})?)$/i;

const DAY_MS = 86_400_000;

type Style = "precise" | "thisYear" | "older";

const OPTIONS: Record<Style, Intl.DateTimeFormatOptions> = {
  precise: {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  },
  thisYear: {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  },
  older: { year: "numeric", month: "short", day: "numeric" },
};

const formatters = new Map<string, Intl.DateTimeFormat>();

// The reader's own zone needs no name; a zone picked in Preferences is shown
// as an explicit offset so the digits are never mistaken for local time.
function formatter(style: Style, timeZone: string): Intl.DateTimeFormat {
  const key = `${style}|${timeZone}`;
  let f = formatters.get(key);
  if (!f) {
    const zone = zoneOption(timeZone);
    f = new Intl.DateTimeFormat(undefined, {
      ...OPTIONS[style],
      timeZone: zone,
      ...(zone && style !== "older" ? { timeZoneName: "shortOffset" } : {}),
    });
    formatters.set(key, f);
  }
  return f;
}

function isoOffset(zone: string): string {
  if (/^z$/i.test(zone)) return "Z";
  const digits = zone.slice(1).replace(/:/g, "");
  return `${zone[0]}${digits.slice(0, 2)}:${digits.slice(2, 4) || "00"}`;
}

export interface DateTimeCellOptions {
  // A Preferences time zone value; defaults to the user's choice.
  timeZone?: string;
  // Set for resource lists: recent instants read as "5 minutes ago" and older
  // ones as a short date. Without it (data grids) every instant keeps its
  // full date and time to the second.
  now?: number;
}

// Dates and timestamps without a zone are calendar values: converting them
// through the browser's zone shifts them, so they are shown as sent. A value
// carrying an offset names an instant and is shown in the time zone chosen in
// Preferences. The cell's tooltip carries the exact value as sent.
export function formatDateTimeCell(
  value: string,
  {
    timeZone = usePreferencesState().values.value.timeZone,
    now,
  }: DateTimeCellOptions = {},
): string {
  const match = ZONED.exec(value.trim());
  if (!match) return value;
  const at = new Date(`${match[1]}T${match[2]}${isoOffset(match[3])}`);
  if (Number.isNaN(at.getTime())) return value;
  if (now === undefined) return formatter("precise", timeZone).format(at);
  const age = now - at.getTime();
  if (Math.abs(age) < DAY_MS) return relativeTime(at, new Date(now));
  const sameYear =
    new Date(now).getFullYear() === at.getFullYear() &&
    Math.abs(age) < 300 * DAY_MS;
  return formatter(sameYear ? "thisYear" : "older", timeZone).format(at);
}

// Data-grid columns declare nullability; there NULL is a value of its own and
// must not look like an empty string or a missing field.
export function nullCellText(col: ColumnSpec): string {
  return col.nullable === undefined ? "—" : "NULL";
}

export function isSqlNull(col: ColumnSpec, value: unknown): boolean {
  return value === null && col.nullable !== undefined;
}
