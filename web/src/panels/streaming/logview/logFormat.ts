import type { LogLevel } from "./logLevel";

const timeFormat = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  fractionalSecondDigits: 3,
  hourCycle: "h23",
});
const dateFormat = new Intl.DateTimeFormat(undefined, {
  month: "short",
  day: "2-digit",
});

function sameDay(a: Date, b: Date): boolean {
  return (
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  );
}

export function formatLogTime(ts: number, now: Date = new Date()): string {
  const date = new Date(ts);
  const time = timeFormat.format(date);
  return sameDay(date, now) ? time : `${dateFormat.format(date)} ${time}`;
}

export const levelLabel: Record<LogLevel, string> = {
  error: "ERR",
  warn: "WRN",
  info: "INF",
  debug: "DBG",
};

export const levelRowClass: Record<LogLevel, string> = {
  error:
    "border-l-red-500 bg-red-500/5 text-red-700 dark:bg-red-500/10 dark:text-red-300",
  warn: "border-l-amber-500 bg-amber-500/5 text-amber-800 dark:bg-amber-500/10 dark:text-amber-200",
  info: "border-l-sky-500/60",
  debug: "border-l-surface-300 text-surface-500 dark:border-l-surface-600",
};

export const levelBadgeClass: Record<LogLevel, string> = {
  error: "text-red-600 dark:text-red-400",
  warn: "text-amber-600 dark:text-amber-400",
  info: "text-sky-600 dark:text-sky-400",
  debug: "text-surface-400",
};

const SOURCE_COLORS = [
  "text-indigo-600 dark:text-indigo-400",
  "text-emerald-600 dark:text-emerald-400",
  "text-fuchsia-600 dark:text-fuchsia-400",
  "text-cyan-700 dark:text-cyan-400",
  "text-orange-600 dark:text-orange-400",
  "text-violet-600 dark:text-violet-400",
  "text-teal-700 dark:text-teal-400",
  "text-rose-600 dark:text-rose-400",
];

export function sourceClass(source: string): string {
  let hash = 0;
  for (let i = 0; i < source.length; i += 1) {
    hash = (hash * 31 + source.charCodeAt(i)) | 0;
  }
  return SOURCE_COLORS[Math.abs(hash) % SOURCE_COLORS.length];
}
