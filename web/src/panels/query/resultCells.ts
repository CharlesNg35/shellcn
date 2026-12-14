import { formatDateTimeCell } from "../table/cellDisplay";
import { cellText } from "./queryResults";
import { cellJson } from "@/lib/jsonCell";

// A thin adapter over the table panel's cell formatting until the grid's cell
// renderers are shared: it decides alignment and display text from the
// database type the query stream reports.

export type CellKind =
  "number" | "bool" | "datetime" | "json" | "binary" | "text";

const NUMBER =
  /^(int|integer|smallint|bigint|tinyint|mediumint|int2|int4|int8|serial|bigserial|smallserial|numeric|decimal|real|double|float|float4|float8|money|oid|year|unsigned|bit)\b/i;
const DATETIME = /^(timestamp|timestamptz|datetime|date|time|timetz)\b/i;
const BOOL = /^(bool|boolean)\b/i;
const JSONISH = /^(json|jsonb|object|array|document)\b/i;
const BINARY =
  /^(bytea|blob|binary|varbinary|tinyblob|mediumblob|longblob|binData)\b/i;

export function cellKind(type: string | undefined, sample?: unknown): CellKind {
  const t = (type ?? "").trim();
  if (t) {
    if (NUMBER.test(t)) return "number";
    if (DATETIME.test(t)) return "datetime";
    if (BOOL.test(t)) return "bool";
    if (JSONISH.test(t)) return "json";
    if (BINARY.test(t)) return "binary";
    return "text";
  }
  if (typeof sample === "number" || typeof sample === "bigint") return "number";
  if (typeof sample === "boolean") return "bool";
  if (sample && typeof sample === "object") return "json";
  return "text";
}

export function displayCell(value: unknown, kind: CellKind): string {
  if (kind === "datetime" && typeof value === "string") {
    return formatDateTimeCell(value);
  }
  return cellText(value);
}

export function isRightAligned(kind: CellKind): boolean {
  return kind === "number";
}

// toTSV renders cells as tab-separated text, the format spreadsheets and
// other database tools paste cleanly.
export function toTSV(columns: string[], rows: unknown[][]): string {
  const cell = (v: unknown) => {
    if (v === null || v === undefined) return "";
    const s = typeof v === "object" ? cellJson(v) : String(v);
    return /[\t\n\r"]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
  };
  return [
    columns.map(cell).join("\t"),
    ...rows.map((r) => r.map(cell).join("\t")),
  ].join("\n");
}
