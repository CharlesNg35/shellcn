import {
  LOCAL_TIME_ZONE,
  UTC_TIME_ZONE,
  type DateFormat,
} from "../stores/preferences";

export interface DateTimePrefs {
  dateFormat: DateFormat;
  timeZone: string;
}

const RELATIVE_UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 24 * 3600],
  ["month", 30 * 24 * 3600],
  ["week", 7 * 24 * 3600],
  ["day", 24 * 3600],
  ["hour", 3600],
  ["minute", 60],
];

function toDate(value: Date | string | number): Date | null {
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

function zoneOption(timeZone: string): string | undefined {
  if (timeZone === LOCAL_TIME_ZONE) return undefined;
  if (timeZone === UTC_TIME_ZONE) return "UTC";
  return timeZone;
}

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

function isoInZone(date: Date, timeZone: string): string {
  const zone = zoneOption(timeZone);
  if (zone === "UTC") return date.toISOString().replace(/\.\d{3}Z$/, "Z");
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat("en-CA", {
      timeZone: zone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
      hourCycle: "h23",
    })
      .formatToParts(date)
      .map((p) => [p.type, p.value]),
  );
  return `${parts.year}-${parts.month}-${parts.day} ${pad(Number(parts.hour))}:${parts.minute}:${parts.second}`;
}

export function formatRelative(
  value: Date | string | number,
  now: number = Date.now(),
): string {
  const date = toDate(value);
  if (!date) return "";
  const seconds = Math.round((date.getTime() - now) / 1000);
  const abs = Math.abs(seconds);
  if (abs < 45) return "just now";
  const rtf = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });
  for (const [unit, size] of RELATIVE_UNITS) {
    if (abs >= size || unit === "minute") {
      return rtf.format(Math.round(seconds / size), unit);
    }
  }
  return rtf.format(seconds, "second");
}

// Formats a timestamp the way the user asked for in Preferences, so every
// panel that shows times reads the same.
export function formatDateTime(
  value: Date | string | number | null | undefined,
  prefs: DateTimePrefs,
  now: number = Date.now(),
): string {
  if (value === null || value === undefined || value === "") return "";
  const date = toDate(value);
  if (!date) return String(value);
  switch (prefs.dateFormat) {
    case "iso":
      return isoInZone(date, prefs.timeZone);
    case "relative":
      return formatRelative(date, now);
    default:
      return new Intl.DateTimeFormat(undefined, {
        dateStyle: "medium",
        timeStyle: "medium",
        timeZone: zoneOption(prefs.timeZone),
      }).format(date);
  }
}
