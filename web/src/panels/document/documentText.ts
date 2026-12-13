const SQL_LANGUAGES = new Set([
  "sql",
  "postgres",
  "postgresql",
  "mysql",
  "mariadb",
  "sqlite",
  "mssql",
  "oracle",
]);

const EXTENSIONS: Record<string, string> = {
  json: "json",
  yaml: "yaml",
  yml: "yaml",
  xml: "xml",
  toml: "toml",
  shell: "sh",
  sh: "sh",
  bash: "sh",
};

export function documentExtension(language?: string): string {
  const key = (language ?? "").toLowerCase().trim();
  if (SQL_LANGUAGES.has(key)) return "sql";
  return EXTENSIONS[key] ?? "txt";
}

// The text a content-mode document shows: the named string field of the
// payload, or the payload itself when the route returns a bare string.
export function documentContent(doc: unknown, field: string): string {
  if (typeof doc === "string") return doc;
  if (!doc || typeof doc !== "object") return "";
  const value = (doc as Record<string, unknown>)[field];
  if (value === null || value === undefined) return "";
  return typeof value === "string" ? value : JSON.stringify(value, null, 2);
}

export function isFindShortcut(event: KeyboardEvent): boolean {
  return (
    (event.ctrlKey || event.metaKey) &&
    !event.altKey &&
    !event.shiftKey &&
    event.key.toLowerCase() === "f"
  );
}
