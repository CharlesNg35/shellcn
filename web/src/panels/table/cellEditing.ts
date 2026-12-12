import type {
  Column as ColumnSpec,
  ColumnEditor as ColumnEditorValue,
} from "@/types/projection";
import { ColumnEditor, ColumnType } from "@/types/projection";

export function stableStringify(value: unknown): string {
  if (!value || typeof value !== "object")
    return JSON.stringify(value) ?? "undefined";
  if (Array.isArray(value)) return `[${value.map(stableStringify).join(",")}]`;
  const record = value as Record<string, unknown>;
  return `{${Object.keys(record)
    .sort()
    .map((key) => `${JSON.stringify(key)}:${stableStringify(record[key])}`)
    .join(",")}}`;
}

function isBlank(value: unknown): boolean {
  return value === undefined || value === null || value === "";
}

function serialize(value: unknown): string {
  if (typeof value !== "object") return String(value);
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}

export function fullCellText(value: unknown): string {
  return isBlank(value) ? "—" : serialize(value);
}

// NULL must open as an empty document, otherwise the display placeholder is what
// gets parsed and the caller's "blank means NULL" branch is unreachable.
export function jsonEditorText(value: unknown): string {
  return isBlank(value) ? "" : serialize(value);
}

export function structuredSummary(value: unknown): string {
  if (Array.isArray(value)) return `[${value.length} items]`;
  if (value && typeof value === "object")
    return `{${Object.keys(value as Record<string, unknown>).length} keys}`;
  return fullCellText(value);
}

export function isStructuredValue(value: unknown): boolean {
  return value !== null && typeof value === "object";
}

export function isCellEditable(col: ColumnSpec): boolean {
  return col.editable === true && col.readOnly !== true && Boolean(col.editor);
}

export function isInlineEditor(col: ColumnSpec): boolean {
  return isCellEditable(col) && col.editor !== ColumnEditor.Json;
}

export function isJsonEditor(col: ColumnSpec): boolean {
  return isCellEditable(col) && col.editor === ColumnEditor.Json;
}

export function writableColumns(columns: ColumnSpec[]): ColumnSpec[] {
  return columns.filter(isCellEditable);
}

const NUMERIC = /^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/;

// Numbers stay strings unless a JS number holds them exactly, so a bigint key
// or a decimal is written back digit for digit.
function coerceNumber(col: ColumnSpec, prev: unknown, next: unknown): unknown {
  if (next === null || next === "") return col.nullable ? null : prev;
  if (typeof next === "number") return next;
  const text = String(next).trim();
  if (!NUMERIC.test(text)) return prev;
  const n = Number(text);
  if (Number.isSafeInteger(n) && String(n) === text.replace(/^\+/, ""))
    return n;
  if (!Number.isInteger(n) && String(n) === text) return n;
  return text;
}

export function coerceCellValue(
  col: ColumnSpec,
  prev: unknown,
  next: unknown,
): unknown {
  if (Object.is(next, prev)) return prev;
  if (next === undefined) return prev;
  if (next === null) return col.nullable ? null : prev;
  switch (col.editor) {
    case ColumnEditor.Number:
      return coerceNumber(col, prev, next);
    case ColumnEditor.Toggle:
      return next === true || next === "true";
    default:
      return next;
  }
}

const NUMBER_TYPES = new Set([
  "smallint",
  "integer",
  "int",
  "int2",
  "int4",
  "int8",
  "bigint",
  "tinyint",
  "mediumint",
  "serial",
  "bigserial",
  "smallserial",
  "numeric",
  "decimal",
  "dec",
  "real",
  "double precision",
  "double",
  "float",
  "float4",
  "float8",
  "number",
]);

// typeFamily reduces a database type to its base name: parameters, unsigned
// and zerofill are dropped; arrays stay distinct so they never match a scalar.
function typeFamily(rawType: unknown): string {
  return String(rawType ?? "")
    .toLowerCase()
    .replace(/\(.*?\)/g, "")
    .replace(/\b(unsigned|zerofill)\b/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

export function defaultColumnType(
  rawType: unknown,
): ColumnSpec["type"] | undefined {
  const t = typeFamily(rawType);
  if (!t) return undefined;
  if (t === "bool" || t === "boolean") return ColumnType.Bool;
  if (t === "json" || t === "jsonb") return ColumnType.Json;
  if (NUMBER_TYPES.has(t)) return ColumnType.Number;
  if (t === "date" || t === "datetime" || t.startsWith("timestamp"))
    return ColumnType.DateTime;
  return undefined;
}

export function defaultColumnEditor(rawType: unknown): ColumnEditorValue {
  switch (defaultColumnType(rawType)) {
    case ColumnType.Bool:
      return ColumnEditor.Toggle;
    case ColumnType.Json:
      return ColumnEditor.Json;
    case ColumnType.Number:
      return ColumnEditor.Number;
    default:
      return ColumnEditor.Text;
  }
}

export function cellValueEquals(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (!isStructuredValue(a) || !isStructuredValue(b)) return false;
  return stableStringify(a) === stableStringify(b);
}
