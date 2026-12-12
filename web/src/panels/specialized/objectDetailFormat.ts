import { formatTimeAgo } from "@vueuse/core";
import {
  ColumnType,
  type ColumnType as ColumnTypeValue,
  type ObjectDetailField,
  type Row,
} from "@/types/projection";

export function humanize(key: string): string {
  const spaced = key
    .replace(/[_-]+/g, " ")
    .replace(/([a-z\d])([A-Z])/g, "$1 $2");
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

export function formatBytes(value: number): string {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let n = value;
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i += 1;
  }
  return `${n.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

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

export function formatValue(value: unknown, type?: ColumnTypeValue): string {
  if (value === undefined || value === null || value === "") return "—";
  const numeric = numberValue(value);
  if (type === ColumnType.Bytes && numeric != null) return formatBytes(numeric);
  if (type === ColumnType.Percent && numeric != null) return `${numeric}%`;
  if (type === ColumnType.Duration && numeric != null)
    return formatDurationSeconds(numeric);
  if (type === ColumnType.DateTime && typeof value === "string") {
    return new Date(value).toLocaleString();
  }
  if (type === ColumnType.Json || typeof value === "object") {
    return JSON.stringify(value, null, 2);
  }
  return String(value);
}

function numberValue(value: unknown): number | null {
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && value.trim() !== "") {
    const n = Number(value);
    if (Number.isFinite(n)) return n;
  }
  return null;
}

function clampPercent(value: number | null): number | null {
  if (value == null) return null;
  return Math.max(0, Math.min(100, value));
}

export function valueFor(record: Row, field: ObjectDetailField): unknown {
  return record[field.key];
}

function withUnit(value: string, unit?: string): string {
  return unit && value !== "—" ? `${value} ${unit}` : value;
}

function usableTotal(record: Row, totalKey?: string): number | null {
  if (!totalKey) return null;
  const total = numberValue(record[totalKey]);
  return total != null && total > 0 ? total : null;
}

export function usagePercent(
  record: Row,
  field: ObjectDetailField,
): number | null {
  const usage = field.usage;
  if (!usage) return null;
  if (usage.totalKey && usableTotal(record, usage.totalKey) == null) {
    return null;
  }
  const direct = numberValue(record[usage.percentKey || field.key]);
  if (direct != null) return clampPercent(direct);
  const used = numberValue(record[usage.usedKey || field.key]);
  const total = usableTotal(record, usage.totalKey);
  if (used == null || total == null) return null;
  return clampPercent((used / total) * 100);
}

export function usageMainText(record: Row, field: ObjectDetailField): string {
  const usage = field.usage;
  if (!usage) return formatValue(valueFor(record, field), field.type);

  const percent = usagePercent(record, field);
  const usedKey = usage.usedKey || field.key;
  const totalKey = usage.totalKey;
  const used = formatValue(record[usedKey], usage.usedType ?? field.type);
  if (!totalKey) {
    return percent == null
      ? withUnit(used, usage.unit)
      : `${percent.toFixed(1)}%`;
  }
  if (usableTotal(record, totalKey) == null) {
    return withUnit(used, usage.unit);
  }

  const total = withUnit(
    formatValue(record[totalKey], usage.totalType ?? field.type),
    usage.unit,
  );
  const label = usage.totalLabel || "of";
  if (!usage.usedKey) {
    if (percent == null) return `${used} ${label} ${total}`;
    return `${percent.toFixed(1)}% ${label} ${total}`;
  }
  if (percent == null) return `${used} ${label} ${total}`;
  return `${percent.toFixed(1)}% (${used} ${label} ${total})`;
}

export function usageCaption(record: Row, field: ObjectDetailField): string {
  const usage = field.usage;
  if (!usage) return "";
  const usedKey = usage.usedKey || field.key;
  const totalKey = usage.totalKey;
  if (!totalKey || !usage.usedKey) return "";
  if (usableTotal(record, totalKey) == null) return "";
  const used = formatValue(record[usedKey], usage.usedType ?? field.type);
  const total = withUnit(
    formatValue(record[totalKey], usage.totalType ?? field.type),
    usage.unit,
  );
  return `${used} ${usage.totalLabel || "of"} ${total}`;
}

export function usageToneClass(record: Row, field: ObjectDetailField): string {
  const percent = usagePercent(record, field);
  const usage = field.usage;
  const base = "h-full rounded-full transition-[width] duration-150";
  if (percent == null || !usage) return `${base} bg-primary-500`;
  if (usage.criticalAt && percent >= usage.criticalAt) {
    return `${base} bg-rose-500`;
  }
  if (usage.warnAt && percent >= usage.warnAt) {
    return `${base} bg-amber-500`;
  }
  return `${base} bg-primary-500`;
}

export function isTimeField(field: ObjectDetailField): boolean {
  return (
    field.type === ColumnType.DateTime || field.type === ColumnType.RelativeTime
  );
}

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

export function relativeTime(at: Date, now: Date): string {
  return formatTimeAgo(at, {}, now);
}

const WIDE_TEXT = 48;

// Wide values (JSON, usage bars, long text) take the full row so the
// two-column grid never squeezes them into half the width.
export function isWideField(field: ObjectDetailField, value: unknown): boolean {
  if (field.usage || field.type === ColumnType.Json) return true;
  if (value !== null && typeof value === "object") return true;
  return typeof value === "string" && value.length > WIDE_TEXT;
}
