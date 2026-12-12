export interface KeyValueRow {
  id: number;
  key: string;
  value: string;
  enabled: boolean;
}

export interface HeaderPair {
  key: string;
  value: string;
}

export interface HTTPResponse {
  status?: number;
  statusText?: string;
  durationMs?: number;
  headers?: HeaderPair[] | Record<string, string>;
  body?: unknown;
}

export interface HTTPRequestDraft {
  method: string;
  url: string;
  headers: KeyValueRow[];
  body: string;
}

export const MAX_DISPLAY_CHARS = 2 * 1024 * 1024;
export const DEFAULT_METHODS = ["GET", "POST", "PUT", "PATCH", "DELETE"];
const BODYLESS = new Set(["GET", "HEAD"]);

let rowSeq = 0;
export function newRow(key = "", value = "", enabled = true): KeyValueRow {
  rowSeq += 1;
  return { id: rowSeq, key, value, enabled };
}

export function methodAllowsBody(method: string): boolean {
  return !BODYLESS.has(method.toUpperCase());
}

interface SplitUrl {
  base: string;
  query: string;
  hash: string;
}

export function splitUrl(url: string): SplitUrl {
  const hashAt = url.indexOf("#");
  const hash = hashAt >= 0 ? url.slice(hashAt) : "";
  const rest = hashAt >= 0 ? url.slice(0, hashAt) : url;
  const queryAt = rest.indexOf("?");
  if (queryAt < 0) return { base: rest, query: "", hash };
  return { base: rest.slice(0, queryAt), query: rest.slice(queryAt + 1), hash };
}

function safeDecode(part: string): string {
  try {
    return decodeURIComponent(part.replace(/\+/g, " "));
  } catch {
    return part;
  }
}

function encodePart(part: string): string {
  return encodeURIComponent(part)
    .replace(/%2F/gi, "/")
    .replace(/%3A/gi, ":")
    .replace(/%40/gi, "@")
    .replace(/%2C/gi, ",")
    .replace(/%7B/gi, "{")
    .replace(/%7D/gi, "}");
}

export function parseQuery(
  url: string,
): Array<Pick<KeyValueRow, "key" | "value">> {
  const { query } = splitUrl(url);
  if (!query) return [];
  return query
    .split("&")
    .filter((pair) => pair !== "")
    .map((pair) => {
      const eq = pair.indexOf("=");
      return eq < 0
        ? { key: safeDecode(pair), value: "" }
        : {
            key: safeDecode(pair.slice(0, eq)),
            value: safeDecode(pair.slice(eq + 1)),
          };
    });
}

export function buildUrl(url: string, params: readonly KeyValueRow[]): string {
  const { base, hash } = splitUrl(url);
  const query = params
    .filter((p) => p.enabled && p.key !== "")
    .map((p) =>
      p.value === ""
        ? encodePart(p.key)
        : `${encodePart(p.key)}=${encodePart(p.value)}`,
    )
    .join("&");
  return `${base}${query ? `?${query}` : ""}${hash}`;
}

// Re-derives the params grid after the URL was typed, keeping row identity
// where key/value still match and keeping disabled rows (which live only in
// the grid, never in the URL).
export function syncParamsFromUrl(
  url: string,
  previous: readonly KeyValueRow[],
): KeyValueRow[] {
  const pool = previous.filter((p) => p.enabled);
  const next = parseQuery(url).map(({ key, value }) => {
    const at = pool.findIndex((p) => p.key === key && p.value === value);
    if (at >= 0) return pool.splice(at, 1)[0];
    return newRow(key, value);
  });
  return [...next, ...previous.filter((p) => !p.enabled)];
}

export function activeHeaders(rows: readonly KeyValueRow[]): HeaderPair[] {
  return rows
    .filter((h) => h.enabled && h.key.trim())
    .map((h) => ({ key: h.key.trim(), value: h.value }));
}

export function headerValue(rows: readonly HeaderPair[], name: string): string {
  const needle = name.toLowerCase();
  return rows.find((h) => h.key.toLowerCase() === needle)?.value ?? "";
}

export function normalizeHeaders(raw: HTTPResponse["headers"]): HeaderPair[] {
  if (!raw) return [];
  if (Array.isArray(raw)) {
    return raw.map((h) => ({ key: String(h.key), value: String(h.value) }));
  }
  return Object.entries(raw).map(([key, value]) => ({
    key,
    value: Array.isArray(value) ? value.join(", ") : String(value),
  }));
}

export function languageForContentType(
  contentType: string,
  value: string,
): string {
  const normalized = contentType.toLowerCase();
  if (normalized.includes("json")) return "json";
  if (normalized.includes("xml")) return "xml";
  if (normalized.includes("html")) return "html";
  if (normalized.includes("yaml") || normalized.includes("yml")) return "yaml";
  if (normalized.includes("javascript")) return "javascript";
  if (normalized.includes("css")) return "css";
  if (!normalized || normalized.includes("text/plain")) {
    const head = value.slice(0, 64).trimStart();
    if (head.startsWith("{") || head.startsWith("[")) return "json";
  }
  return "plaintext";
}

export function statusSeverity(status?: number): string {
  if (status == null) return "secondary";
  if (status >= 400) return "danger";
  if (status >= 300) return "warn";
  if (status >= 200) return "success";
  return "info";
}

export interface DisplayBody {
  text: string;
  bytes: number;
  truncated: boolean;
}

const encoder = new TextEncoder();

export function byteLength(text: string): number {
  return encoder.encode(text).length;
}

// Pretty-printing re-parses the body, so it only runs under the display cap;
// a larger body is shown as a raw prefix instead of freezing the tab.
export function displayBody(
  body: unknown,
  contentType: string,
  maxChars: number,
): DisplayBody {
  let text: string;
  if (body == null) text = "";
  else if (typeof body === "string") text = body;
  else text = JSON.stringify(body, null, 2) ?? "";
  const bytes = byteLength(text);
  if (text.length > maxChars) {
    return { text: text.slice(0, maxChars), bytes, truncated: true };
  }
  if (typeof body === "string" && contentType.toLowerCase().includes("json")) {
    try {
      text = JSON.stringify(JSON.parse(body), null, 2);
    } catch {
      // Not valid JSON despite the header: show it verbatim.
    }
  }
  return { text, bytes, truncated: false };
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function shellQuote(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`;
}

export function toCurl(draft: HTTPRequestDraft): string {
  const method = draft.method.toUpperCase();
  const parts = ["curl"];
  if (method !== "GET") parts.push("-X", method);
  parts.push(shellQuote(draft.url));
  for (const h of activeHeaders(draft.headers)) {
    parts.push("-H", shellQuote(`${h.key}: ${h.value}`));
  }
  if (draft.body && methodAllowsBody(method)) {
    parts.push("--data-raw", shellQuote(draft.body));
  }
  return parts.join(" ");
}
