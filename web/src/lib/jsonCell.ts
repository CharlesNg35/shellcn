import { isLosslessNumber, parse, stringify } from "lossless-json";

// A JSON document cell (a json/jsonb column) arrives as {"$json": "<text>"}: its
// exact text, so numbers beyond 2^53 or a double's range keep every digit and
// a JSON null stays distinct from SQL NULL (a null cell). The server binds the
// same shape back as text when it is saved. Only a column whose source type is
// json/jsonb is read this way (decodeJsonCells); anywhere else an object of
// that shape, such as a label map, is ordinary data.
export const JSON_TEXT_KEY = "$json";

export class JsonCell {
  readonly [JSON_TEXT_KEY]: string;
  constructor(text: string) {
    this[JSON_TEXT_KEY] = text;
  }
}

export function isJsonCell(value: unknown): value is JsonCell {
  return value instanceof JsonCell;
}

export function jsonCell(text: string): JsonCell {
  return new JsonCell(text);
}

function isWireJsonCell(value: unknown): value is { [JSON_TEXT_KEY]: string } {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const keys = Object.keys(value);
  return (
    keys.length === 1 &&
    keys[0] === JSON_TEXT_KEY &&
    typeof (value as Record<string, unknown>)[JSON_TEXT_KEY] === "string"
  );
}

// isJsonDataType reports whether a column's source type holds JSON documents.
export function isJsonDataType(dataType: unknown): boolean {
  return /^jsonb?$/.test(
    String(dataType ?? "")
      .trim()
      .toLowerCase(),
  );
}

// decodeJsonCells turns the {"$json": …} cells of the given document columns
// into JsonCells, in place; other columns are left as they came.
export function decodeJsonCells(
  row: object,
  keys: readonly (string | number)[],
): void {
  const cells = row as Record<string | number, unknown>;
  for (const k of keys) {
    const v = cells[k];
    if (isWireJsonCell(v)) cells[k] = new JsonCell(v[JSON_TEXT_KEY]);
  }
}

const parsed = new Map<string, { value: unknown } | null>();
const PARSED_MAX = 500;

// parseJsonText parses without losing a digit: numbers become LosslessNumber.
// A document it cannot read as one value (invalid, or with duplicate keys,
// which PostgreSQL's json type keeps) is null, and callers show its text.
export function parseJsonText(text: string): { value: unknown } | null {
  const hit = parsed.get(text);
  if (hit !== undefined) return hit;
  let out: { value: unknown } | null;
  try {
    out = { value: parse(text) };
  } catch {
    out = null;
  }
  if (parsed.size >= PARSED_MAX) parsed.clear();
  parsed.set(text, out);
  return out;
}

// jsonTextError is why text is not one JSON value, or null when it is.
// Duplicate keys are allowed: PostgreSQL's json type stores them as written.
export function jsonTextError(text: string): string | null {
  try {
    parse(text, null, { onDuplicateKey: ({ newValue }) => newValue });
    return null;
  } catch (err) {
    return (err as Error).message;
  }
}

// compactJsonText drops the whitespace between tokens and nothing else, so
// numbers, escapes and key order are exactly as stored.
export function compactJsonText(text: string): string {
  let out = "";
  let inString = false;
  let escaped = false;
  for (const ch of text) {
    if (inString) {
      out += ch;
      if (escaped) escaped = false;
      else if (ch === "\\") escaped = true;
      else if (ch === '"') inString = false;
    } else if (ch === '"') {
      inString = true;
      out += ch;
    } else if (ch !== " " && ch !== "\n" && ch !== "\r" && ch !== "\t") {
      out += ch;
    }
  }
  return out;
}

// prettyJsonText indents a document for reading or editing, numbers as
// written; text it cannot parse is returned as is.
export function prettyJsonText(text: string): string {
  const doc = parseJsonText(text);
  if (!doc) return text;
  return stringify(doc.value, null, 2) ?? text;
}

// structuredCell is a cell's value as plain data: a JSON document cell parsed
// losslessly, anything else unchanged.
export function structuredCell(value: unknown): unknown {
  if (!isJsonCell(value)) return value;
  const doc = parseJsonText(value[JSON_TEXT_KEY]);
  return doc ? doc.value : value[JSON_TEXT_KEY];
}

// cellJson is a cell value as JSON text: a document cell's own text (one line,
// or indented with space), anything else stringified with exact numbers.
export function cellJson(value: unknown, space?: number): string {
  if (isJsonCell(value)) {
    const text = value[JSON_TEXT_KEY];
    return space ? prettyJsonText(text) : compactJsonText(text);
  }
  return stringify(value, null, space) ?? "";
}

export { isLosslessNumber };
