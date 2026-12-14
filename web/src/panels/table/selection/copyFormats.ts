import type { SQLCopy } from "@/types/projection";
import { cellCopyText } from "../cells/cellFormat";
import { stringify } from "lossless-json";
import { cellJson, structuredCell } from "@/lib/jsonCell";

// TSV escapes nothing in practice; tabs and newlines inside a value would break
// the grid a spreadsheet pastes, so they become spaces.
function tsvField(value: unknown): string {
  return cellCopyText(value).replace(/[\t\r\n]+/g, " ");
}

export function toTSV(
  keys: string[],
  rows: readonly Record<string, unknown>[],
  header = false,
): string {
  const lines = rows.map((r) => keys.map((k) => tsvField(r[k])).join("\t"));
  if (header) lines.unshift(keys.join("\t"));
  return lines.join("\n");
}

export function toJSONText(
  keys: string[],
  rows: readonly Record<string, unknown>[],
): string {
  const objects = rows.map((r) =>
    Object.fromEntries(keys.map((k) => [k, structuredCell(r[k] ?? null)])),
  );
  return (
    stringify(objects.length === 1 ? objects[0] : objects, null, 2) ?? "null"
  );
}

function quoteIdent(name: string, quote: SQLCopy["quote"]): string {
  const q = quote === "backtick" ? "`" : '"';
  return `${q}${name.split(q).join(q + q)}${q}`;
}

function sqlLiteral(value: unknown, quote: SQLCopy["quote"]): string {
  if (value === null || value === undefined) return "NULL";
  if (typeof value === "boolean") return value ? "TRUE" : "FALSE";
  if (typeof value === "number" && Number.isFinite(value)) return String(value);
  // Strings stay quoted even when numeric: the database casts them, and a
  // bigint or decimal keeps every digit.
  const text = typeof value === "object" ? cellJson(value) : String(value);
  const escaped = text.replace(/'/g, "''");
  // MySQL's default mode treats a backslash in a literal as an escape.
  return `'${quote === "backtick" ? escaped.replace(/\\/g, "\\\\") : escaped}'`;
}

export interface InsertColumn {
  key: string;
  dataType?: string;
  redacted?: boolean;
}

const BYTE_TYPE =
  /^\s*(bytea|blob|tinyblob|mediumblob|longblob|binary|varbinary)\b/i;
const UUID_TEXT =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function idLike(key: string): boolean {
  const k = key.trim().toLowerCase();
  return k === "id" || k === "_id" || k.endsWith("_id");
}

// byteHex recovers a binary cell's bytes from how the server displays them:
// "0x…" hex, a 12- or 16-byte id as hex or a UUID, else the bytes as text.
function byteHex(key: string, value: string): string {
  if (/^0x(?:[0-9a-f]{2})*$/i.test(value)) return value.slice(2).toLowerCase();
  if (idLike(key)) {
    if (UUID_TEXT.test(value)) return value.replace(/-/g, "").toLowerCase();
    if (/^[0-9a-f]{24}$/i.test(value)) return value.toLowerCase();
  }
  return [...new TextEncoder().encode(value)]
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

function columnLiteral(
  col: InsertColumn,
  value: unknown,
  quote: SQLCopy["quote"],
): string {
  // The grid holds a mask, never the value: a copied INSERT must not write it.
  if (col.redacted) return "NULL /* redacted */";
  if (
    typeof value === "string" &&
    col.dataType &&
    BYTE_TYPE.test(col.dataType)
  ) {
    const hex = byteHex(col.key, value);
    return quote === "backtick" ? `X'${hex}'` : `'\\x${hex}'::bytea`;
  }
  return sqlLiteral(value, quote);
}

// toSQLInsert renders one INSERT per row for a SQL grid's qualified table.
export function toSQLInsert(
  table: string[],
  quote: SQLCopy["quote"],
  columns: readonly (string | InsertColumn)[],
  rows: readonly Record<string, unknown>[],
): string {
  const specs = columns.map((c) => (typeof c === "string" ? { key: c } : c));
  const target = table
    .filter(Boolean)
    .map((p) => quoteIdent(p, quote))
    .join(".");
  const cols = specs.map((c) => quoteIdent(c.key, quote)).join(", ");
  return rows
    .map(
      (r) =>
        `INSERT INTO ${target} (${cols}) VALUES (${specs
          .map((c) => columnLiteral(c, r[c.key], quote))
          .join(", ")});`,
    )
    .join("\n");
}
