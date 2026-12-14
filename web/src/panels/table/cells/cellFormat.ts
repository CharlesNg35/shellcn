import type { Column as ColumnSpec, Icon, Row } from "@/types/projection";
import { ColumnType } from "@/types/projection";
import {
  formatBytes,
  formatDurationSeconds,
  formatNumber,
  formatPercent,
} from "@/lib/format";
import { formatDateTimeCell, nullCellText } from "../cellDisplay";
import {
  cellJson,
  compactJsonText,
  isJsonCell,
  isLosslessNumber,
  JSON_TEXT_KEY,
  structuredCell,
} from "@/lib/jsonCell";
import { fullCellText, isStructuredValue } from "../cellEditing";
import { listItems, listText } from "../../shared/listValue";

const NUMERIC_TYPES = new Set<string>([
  ColumnType.Number,
  ColumnType.Percent,
  ColumnType.Bytes,
  ColumnType.Duration,
]);

// Numbers read right-aligned in tabular figures, as in every pro grid.
export function isNumericColumn(col: ColumnSpec): boolean {
  return NUMERIC_TYPES.has(col.type ?? "");
}

const ISO_INSTANT =
  /^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})$/i;

// inferColumnType types an undeclared column from the page's values, so an
// inferred grid still aligns numbers and formats timestamps.
export function inferColumnType(
  rows: readonly Row[],
  key: string,
): ColumnSpec["type"] | undefined {
  let seen = 0;
  let numbers = 0;
  let instants = 0;
  let bools = 0;
  let structured = 0;
  for (const row of rows) {
    const v = row[key];
    if (v === null || v === undefined || v === "") continue;
    seen++;
    if (typeof v === "number") numbers++;
    else if (typeof v === "boolean") bools++;
    else if (isStructuredValue(v)) structured++;
    else if (typeof v === "string" && ISO_INSTANT.test(v)) instants++;
    if (seen >= 50) break;
  }
  if (!seen) return undefined;
  if (numbers === seen) return ColumnType.Number;
  if (instants === seen) return ColumnType.DateTime;
  if (bools === seen) return ColumnType.Bool;
  if (structured === seen) return ColumnType.Json;
  return undefined;
}

// Grid numbers stay ungrouped and, without a declared precision, exact: they
// are data a user copies and edits, not a summary.
function numberCell(v: number, col: ColumnSpec): string {
  if (col.type === ColumnType.Percent) return formatPercent(v, col.precision);
  if (col.precision == null) return String(v);
  return formatNumber(v, { precision: col.precision, grouping: false });
}

export function formatRelativeTime(v: string, now: number): string {
  const ts = Date.parse(v);
  if (Number.isNaN(ts)) return v;
  const seconds = Math.floor(Math.max(0, now - ts) / 1000);
  if (seconds < 5) return "just now";
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return `${hours}h`;
  return `${Math.floor(hours / 24)}d`;
}

const PREVIEW_MAX = 120;

// structuredPreview is a one-line, Compass-style rendering of a document or
// array: keys and scalars inline, nested containers elided.
export function structuredPreview(value: unknown, depth = 0): string {
  if (isLosslessNumber(value)) return value.toString();
  if (Array.isArray(value)) {
    if (depth > 0) return `[${value.length}]`;
    const parts = value
      .slice(0, 8)
      .map((item) => structuredPreview(item, depth + 1));
    const more = value.length > 8 ? `, … +${value.length - 8}` : "";
    return clip(`[${parts.join(", ")}${more}]`);
  }
  if (value && typeof value === "object") {
    const entries = Object.entries(value as Record<string, unknown>);
    if (depth > 0) return entries.length ? "{…}" : "{}";
    const parts = entries
      .slice(0, 8)
      .map(([k, v]) => `${k}: ${structuredPreview(v, depth + 1)}`);
    const more = entries.length > 8 ? `, … +${entries.length - 8}` : "";
    return clip(`{${parts.join(", ")}${more}}`);
  }
  if (typeof value === "string")
    return depth > 0 ? JSON.stringify(value) : value;
  return String(value);
}

function clip(text: string): string {
  return text.length > PREVIEW_MAX
    ? `${text.slice(0, PREVIEW_MAX - 1)}…`
    : text;
}

// cellText is the visible text of a cell; null/empty/missing stay distinct.
export function cellText(row: Row, col: ColumnSpec, now: number): string {
  if (col.type === ColumnType.Badge && col.textKey) {
    const text = row[col.textKey];
    if (text !== undefined && text !== null && text !== "") return String(text);
  }
  const v = row[col.key];
  if (v === null) return nullCellText(col);
  if (v === "" && col.nullable !== undefined) return "";
  if (v === undefined || v === "") return "—";
  switch (col.type) {
    case ColumnType.List: {
      const items = listItems(v);
      if (items) return items.length ? listText(items) : "—";
      break;
    }
    case ColumnType.Icon:
      if (typeof v === "string") return v;
      if (typeof v === "object" && "value" in v) return String(v.value);
      return "—";
    case ColumnType.Bool:
      if (typeof v === "number") return String(v !== 0);
      break;
    case ColumnType.Bytes:
      if (typeof v === "number") return formatBytes(v);
      break;
    case ColumnType.Duration:
      if (typeof v === "number") return formatDurationSeconds(v);
      break;
    case ColumnType.Number:
    case ColumnType.Percent:
      if (typeof v === "number") return numberCell(v, col);
      break;
    case ColumnType.RelativeTime:
      if (typeof v === "string") return formatRelativeTime(v, now);
      break;
    case ColumnType.DateTime:
      // A backend-typed column is table data and keeps full precision; a
      // resource list reads better as "2 hours ago" / "Mar 4, 09:15".
      if (typeof v === "string")
        return formatDateTimeCell(v, { now: col.dataType ? undefined : now });
      break;
  }
  if (isStructuredValue(v)) return structuredPreview(structuredCell(v));
  if (isJsonCell(v)) return compactJsonText(v[JSON_TEXT_KEY]);
  return String(v);
}

// cellFullText is the complete value for tooltips, the value viewer and copy.
export function cellFullText(row: Row, col: ColumnSpec, now: number): string {
  const v = row[col.key];
  if (v === null) return nullCellText(col);
  if (v === "" && col.nullable !== undefined) return "Empty string";
  if (v === undefined || v === "") return "—";
  // The hover shows a timestamp exactly as sent (ISO 8601, with its zone).
  if (
    (col.type === ColumnType.RelativeTime ||
      col.type === ColumnType.DateTime) &&
    typeof v === "string"
  ) {
    return v;
  }
  return isStructuredValue(v) || isJsonCell(v)
    ? fullCellText(v)
    : cellText(row, col, now);
}

// cellCopyText is what Ctrl+C puts on the clipboard: the raw value, not its
// display form, so pasting into another tool keeps exact digits and ISO dates.
export function cellCopyText(value: unknown): string {
  if (value === null || value === undefined) return "";
  if (typeof value === "object") return cellJson(value);
  return String(value);
}

export function iconCell(row: Row, col: ColumnSpec): Icon | null {
  const v = row[col.key];
  if (!v) return null;
  if (typeof v === "string") return { type: "lucide", value: v };
  if (
    typeof v === "object" &&
    "type" in v &&
    "value" in v &&
    typeof v.type === "string" &&
    typeof v.value === "string"
  ) {
    return v as Icon;
  }
  return null;
}
