const MAX_JSON_CHARS = 1024 * 1024;

// The structured payload of a log line: the whole line when it is JSON, or the
// object it ends with ("request done {...}"). Null when there is none.
export function logJson(text: string): unknown {
  if (text.length > MAX_JSON_CHARS) return null;
  const trimmed = text.trim();
  const start = /^[{[]/.test(trimmed) ? 0 : trimmed.indexOf("{");
  if (start < 0 || !/[}\]]$/.test(trimmed)) return null;
  try {
    const value: unknown = JSON.parse(trimmed.slice(start));
    return value !== null && typeof value === "object" ? value : null;
  } catch {
    return null;
  }
}

// Lines up to this size are parsed to decide; longer ones (rare, and opened
// on demand) go by shape alone so rendering a row stays cheap.
const PARSE_TO_CHECK = 64 * 1024;

// Whether a row offers the JSON view: only for lines that really hold JSON.
export function looksLikeJson(text: string): boolean {
  const trimmed = text.trimEnd();
  if (!trimmed.endsWith("}") || !trimmed.includes("{")) return false;
  return text.length > PARSE_TO_CHECK || logJson(text) !== null;
}
