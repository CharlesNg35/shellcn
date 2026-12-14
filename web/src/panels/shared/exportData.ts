import { isNumericText } from "@/lib/exactNumber";
import { stringify } from "lossless-json";
import { cellJson, structuredCell } from "@/lib/jsonCell";

// Generic, client-side result export shared by every data panel (table grids,
// query results) — plugin-agnostic, no backend involvement. Exports the rows
// currently loaded in the panel.

export type ExportFormat = "csv" | "json";

function cell(value: unknown): string {
  if (value === null || value === undefined) return "";
  if (typeof value === "object") return cellJson(value);
  return String(value);
}

const FORMULA_SIGN = /^[=+\-@\uFF1D\uFF0B\uFF0D\uFF20]/;

// Spreadsheets execute a cell that starts like a formula, so exported data
// (which may come from anyone) is prefixed with a quote to stay text. Some
// skip leading whitespace (NBSP included) and read full-width signs, so those
// count too. Plain numbers such as -5 cannot be formulas and stay numbers.
// The server's exporter applies the same rule (internal/export/write.go); both
// are tested against internal/export/testdata/formula.json.
export function looksLikeFormula(s: string): boolean {
  // The raw text decides: "\t-5" or "\r+1" is not a plain number once the
  // leading control character is seen.
  if (s === s.trim() && isNumericText(s)) return false;
  if (s.startsWith("\t") || s.startsWith("\r")) return true;
  // \s covers whitespace and the byte-order mark, the server's ignoredLead.
  return FORMULA_SIGN.test(s.replace(/^\s+/u, ""));
}

function csvField(value: unknown): string {
  let s = cell(value);
  if (looksLikeFormula(s)) s = `'${s}`;
  return /[",\n\r\t]/.test(s) || s.startsWith("'")
    ? `"${s.replace(/"/g, '""')}"`
    : s;
}

export function toCSV(columns: string[], rows: unknown[][]): string {
  const lines = [columns.map(csvField).join(",")];
  for (const row of rows) {
    lines.push(columns.map((_, i) => csvField(row[i])).join(","));
  }
  return lines.join("\r\n");
}

export function toJSON(columns: string[], rows: unknown[][]): string {
  const objects = rows.map((row) =>
    Object.fromEntries(
      columns.map((c, i) => [c, structuredCell(row[i] ?? null)]),
    ),
  );
  return stringify(objects, null, 2) ?? "[]";
}

function timestamp(): string {
  return new Date().toISOString().replace(/[:.]/g, "-").slice(0, 19);
}

function download(filename: string, mime: string, content: string): void {
  const blob = new Blob([content], { type: `${mime};charset=utf-8` });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}

export function exportText(name: string, text: string): void {
  download(`${name || "export"}-${timestamp()}.txt`, "text/plain", text);
}

// exportMatrix downloads column-aligned rows (query results: rows are arrays).
export function exportMatrix(
  name: string,
  columns: string[],
  rows: unknown[][],
  format: ExportFormat,
): void {
  const base = `${name || "export"}-${timestamp()}`;
  if (format === "json") {
    download(`${base}.json`, "application/json", toJSON(columns, rows));
  } else {
    download(`${base}.csv`, "text/csv", `\uFEFF${toCSV(columns, rows)}`);
  }
}

// exportRecords downloads keyed rows (table grids: rows are objects). Columns
// list the keys to include, in order.
export function exportRecords(
  name: string,
  columns: string[],
  rows: Record<string, unknown>[],
  format: ExportFormat,
): void {
  const matrix = rows.map((row) => columns.map((c) => row[c]));
  exportMatrix(name, columns, matrix, format);
}
