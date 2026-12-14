// The one place numbers, sizes, rates and durations become text. Panels,
// dialogs and the shell import from here instead of rolling their own.

const BYTE_UNITS = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];

// formatBytes uses binary multiples with IEC labels: "512 B", "1.5 MiB".
export function formatBytes(bytes: number | null | undefined): string {
  if (bytes == null || !Number.isFinite(bytes)) return "—";
  const sign = bytes < 0 ? "-" : "";
  let n = Math.abs(bytes);
  let i = 0;
  while (n >= 1024 && i < BYTE_UNITS.length - 1) {
    n /= 1024;
    i += 1;
  }
  return i === 0
    ? `${sign}${Math.round(n)} B`
    : `${sign}${n.toFixed(1)} ${BYTE_UNITS[i]}`;
}

export function formatRate(bytesPerSecond: number | null | undefined): string {
  const bytes = formatBytes(bytesPerSecond);
  return bytes === "—" ? bytes : `${bytes}/s`;
}

// formatDurationSeconds keeps the two most significant units: "35d 19h".
export function formatDurationSeconds(value: number): string {
  let remaining = Math.max(0, Math.floor(value));
  const days = Math.floor(remaining / 86400);
  remaining %= 86400;
  const hours = Math.floor(remaining / 3600);
  remaining %= 3600;
  const minutes = Math.floor(remaining / 60);
  const seconds = remaining % 60;
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes}m ${seconds}s`;
  return `${seconds}s`;
}

export function formatDurationMs(ms: number): string {
  return formatDurationSeconds(Math.round(ms / 1000));
}

const numberFormats = new Map<string, Intl.NumberFormat>();

function numberFormat(
  minDigits: number,
  maxDigits: number,
  grouping: boolean,
): Intl.NumberFormat {
  const key = `${minDigits}:${maxDigits}:${grouping}`;
  let fmt = numberFormats.get(key);
  if (!fmt) {
    fmt = new Intl.NumberFormat("en-US", {
      minimumFractionDigits: minDigits,
      maximumFractionDigits: maxDigits,
      useGrouping: grouping,
    });
    numberFormats.set(key, fmt);
  }
  return fmt;
}

export interface NumberOptions {
  // Fixed fraction digits; without it up to maxFraction digits are shown.
  precision?: number;
  maxFraction?: number;
  grouping?: boolean;
}

// formatNumber: "1,234,567", "2.72"; precision pins the fraction digits.
export function formatNumber(value: number, opts: NumberOptions = {}): string {
  if (!Number.isFinite(value)) return "—";
  const grouping = opts.grouping ?? true;
  if (opts.precision != null) {
    return numberFormat(opts.precision, opts.precision, grouping).format(value);
  }
  return numberFormat(0, opts.maxFraction ?? 2, grouping).format(value);
}

// formatPercent takes a value already in percent: 3.31 -> "3.3%".
export function formatPercent(value: number, precision?: number): string {
  if (!Number.isFinite(value)) return "—";
  return `${formatNumber(value, { precision, maxFraction: 1 })}%`;
}

// Server errors arrive as Go-style lower-case fragments.
export function sentence(text: string | null | undefined): string {
  const trimmed = text?.trim() ?? "";
  return trimmed ? trimmed[0].toUpperCase() + trimmed.slice(1) : "";
}
