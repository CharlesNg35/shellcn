import type { SQLCopy } from "@/types/projection";
import { cellCopyText } from "../cells/cellFormat";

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
    Object.fromEntries(keys.map((k) => [k, r[k] ?? null])),
  );
  return JSON.stringify(objects.length === 1 ? objects[0] : objects, null, 2);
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
  const text =
    typeof value === "object" ? JSON.stringify(value) : String(value);
  const escaped = text.replace(/'/g, "''");
  // MySQL's default mode treats a backslash in a literal as an escape.
  return `'${quote === "backtick" ? escaped.replace(/\\/g, "\\\\") : escaped}'`;
}

// toSQLInsert renders one INSERT per row for a SQL grid's qualified table.
export function toSQLInsert(
  table: string[],
  quote: SQLCopy["quote"],
  keys: string[],
  rows: readonly Record<string, unknown>[],
): string {
  const target = table
    .filter(Boolean)
    .map((p) => quoteIdent(p, quote))
    .join(".");
  const cols = keys.map((k) => quoteIdent(k, quote)).join(", ");
  return rows
    .map(
      (r) =>
        `INSERT INTO ${target} (${cols}) VALUES (${keys
          .map((k) => sqlLiteral(r[k], quote))
          .join(", ")});`,
    )
    .join("\n");
}
