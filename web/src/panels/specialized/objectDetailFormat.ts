export { isUnsetTime, parseTime, relativeTime } from "../shared/timeFormat";
export { formatBytes, formatDurationSeconds } from "@/lib/format";
import {
  formatBytes,
  formatDurationSeconds,
  formatNumber,
  formatPercent,
} from "@/lib/format";
import {
  ColumnType,
  type ColumnType as ColumnTypeValue,
  type ObjectDetailField,
  type Row,
} from "@/types/projection";
import {
  thresholdLabel,
  thresholdLevel,
  thresholdTextClass,
  type ThresholdLevel,
} from "../streaming/metrics/units";
import { listItems, listText } from "../shared/listValue";

export function humanize(key: string): string {
  const spaced = key
    .replace(/[_-]+/g, " ")
    .replace(/([a-z\d])([A-Z])/g, "$1 $2");
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

export interface NumberFormat {
  precision?: number;
  unit?: string;
}

function withUnit(value: string, unit?: string): string {
  return unit && value !== "—" ? `${value} ${unit}` : value;
}

// boolValue reads a boolean from a native boolean, or from a 0/1 or
// "true"/"false" value when the field is declared bool; otherwise null.
export function boolValue(
  value: unknown,
  type?: ColumnTypeValue,
): boolean | null {
  if (typeof value === "boolean") return value;
  if (type !== ColumnType.Bool) return null;
  if (typeof value === "number") return value !== 0;
  if (typeof value === "string") {
    const v = value.trim().toLowerCase();
    if (v === "true" || v === "1" || v === "yes") return true;
    if (v === "false" || v === "0" || v === "no") return false;
  }
  return null;
}

export function formatValue(
  value: unknown,
  type?: ColumnTypeValue,
  opts: NumberFormat = {},
): string {
  if (value === undefined || value === null || value === "") return "—";
  const bool = boolValue(value, type);
  if (bool !== null) return bool ? "Yes" : "No";
  const numeric = numberValue(value);
  if (type === ColumnType.Bytes && numeric != null) return formatBytes(numeric);
  if (type === ColumnType.Percent && numeric != null)
    return formatPercent(numeric, opts.precision);
  if (type === ColumnType.Duration && numeric != null)
    return formatDurationSeconds(numeric);
  if (type === ColumnType.Number && numeric != null)
    return withUnit(
      formatNumber(numeric, { precision: opts.precision }),
      opts.unit,
    );
  if (type === ColumnType.DateTime && typeof value === "string") {
    return new Date(value).toLocaleString();
  }
  const items = type === ColumnType.List ? listItems(value) : null;
  if (items) return listText(items);
  if (type === ColumnType.Json || typeof value === "object") {
    return JSON.stringify(value, null, 2);
  }
  if (typeof value === "number" && !Number.isInteger(value)) {
    return withUnit(formatNumber(value, { grouping: false }), opts.unit);
  }
  return withUnit(String(value), typeof value === "number" ? opts.unit : "");
}

export function formatFieldValue(
  value: unknown,
  field: ObjectDetailField,
): string {
  return formatValue(value, field.type, {
    precision: field.precision,
    unit: field.unit,
  });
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

// A meter reading keeps a fixed decimal so it doesn't jitter between updates.
export function usagePercentText(
  record: Row,
  field: ObjectDetailField,
): string {
  const percent = usagePercent(record, field);
  return percent == null ? "—" : formatPercent(percent, field.precision ?? 1);
}

export function usageMainText(record: Row, field: ObjectDetailField): string {
  const usage = field.usage;
  if (!usage) return formatFieldValue(valueFor(record, field), field);

  const percent = usagePercent(record, field);
  const usedKey = usage.usedKey || field.key;
  const totalKey = usage.totalKey;
  const used = formatValue(record[usedKey], usage.usedType ?? field.type);
  if (!totalKey) {
    return percent == null
      ? withUnit(used, usage.unit)
      : usagePercentText(record, field);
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
    return `${usagePercentText(record, field)} ${label} ${total}`;
  }
  if (percent == null) return `${used} ${label} ${total}`;
  // The caption under the meter already reads "used of total".
  return usagePercentText(record, field);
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

function usageLevel(record: Row, field: ObjectDetailField): ThresholdLevel {
  const percent = usagePercent(record, field);
  const usage = field.usage;
  if (percent == null || !usage) return "ok";
  return thresholdLevel(
    percent,
    usage.warnAt,
    usage.criticalAt,
    usage.lowerIsWorse,
  );
}

// usageLevelText labels a usage past its thresholds in words and tone, since
// a bar near 0% shows no colour.
export function usageLevelText(
  record: Row,
  field: ObjectDetailField,
): { label: string; class: string } | null {
  const level = usageLevel(record, field);
  if (level === "ok") return null;
  return {
    label: thresholdLabel(level, field.usage?.lowerIsWorse),
    class: thresholdTextClass[level],
  };
}

export function usageToneClass(record: Row, field: ObjectDetailField): string {
  const base = "h-full rounded-full transition-[width] duration-150";
  switch (usageLevel(record, field)) {
    case "critical":
      return `${base} bg-rose-500`;
    case "warn":
      return `${base} bg-amber-500`;
    default:
      return `${base} bg-primary-500`;
  }
}

export function isTimeField(field: ObjectDetailField): boolean {
  return (
    field.type === ColumnType.DateTime || field.type === ColumnType.RelativeTime
  );
}

const WIDE_TEXT = 48;
const WIDE_TOKEN = /\S{25,}/;

// Wide values (JSON, usage bars, long text) take the full row so the
// two-column grid never squeezes them into half the width.
export function isWideField(field: ObjectDetailField, value: unknown): boolean {
  if (field.usage || field.type === ColumnType.Json) return true;
  if (value !== null && typeof value === "object") return true;
  if (typeof value !== "string") return false;
  // A long unbroken token (image ref, digest, path) gets the full row rather
  // than breaking inside the identifier.
  return value.length > WIDE_TEXT || WIDE_TOKEN.test(value);
}

// Fields that take the whole row of the two-column grid: wide values, and a
// narrow value with no narrow partner beside it, so every row and its
// divider spans the card.
export function fullRowKeys(
  fields: ObjectDetailField[],
  valueOf: (field: ObjectDetailField) => unknown,
): Set<string> {
  const wide = fields.map((f) => isWideField(f, valueOf(f)));
  const full = new Set<string>();
  let paired = false;
  fields.forEach((field, i) => {
    if (wide[i]) {
      full.add(field.key);
      paired = false;
    } else if (paired) {
      paired = false;
    } else if (i + 1 < fields.length && !wide[i + 1]) {
      paired = true;
    } else {
      full.add(field.key);
    }
  });
  return full;
}
