export function parseTime(value: unknown): Date | null {
  if (typeof value !== "string" && typeof value !== "number") return null;
  const at = new Date(value);
  return Number.isNaN(at.getTime()) ? null : at;
}

// Engines report "never" as a zero time (Go's 0001-01-01, or the Unix epoch).
export function isUnsetTime(value: unknown): boolean {
  const at = parseTime(value);
  return at !== null && at.getUTCFullYear() < 1971;
}

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 86400],
  ["month", 30 * 86400],
  ["day", 86400],
  ["hour", 3600],
  ["minute", 60],
  ["second", 1],
];

const formatters = new Map<string, Intl.RelativeTimeFormat>();

function formatter(locale?: string): Intl.RelativeTimeFormat {
  const key = locale ?? "";
  let f = formatters.get(key);
  if (!f) {
    f = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
    formatters.set(key, f);
  }
  return f;
}

export function relativeTime(at: Date, now: Date, locale?: string): string {
  const seconds = Math.round((at.getTime() - now.getTime()) / 1000);
  const abs = Math.abs(seconds);
  const [unit, size] = UNITS.find(([, s]) => abs >= s) ?? ["second", 1];
  return formatter(locale).format(Math.trunc(seconds / size), unit);
}
