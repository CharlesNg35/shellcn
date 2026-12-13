// Editor languages sql-formatter knows, mapped to its dialect names.
const SQL_DIALECTS: Record<string, string> = {
  sql: "sql",
  postgres: "postgresql",
  postgresql: "postgresql",
  mysql: "mysql",
  mariadb: "mariadb",
  sqlite: "sqlite",
  mssql: "transactsql",
  oracle: "plsql",
};

export function canFormat(language: string | undefined): boolean {
  const lang = (language ?? "").toLowerCase();
  return lang in SQL_DIALECTS || lang === "json";
}

// formatQuery pretty-prints a query; the formatter loads on first use. A query
// it cannot parse is reported, never mangled.
export async function formatQuery(
  text: string,
  language: string | undefined,
): Promise<string> {
  const lang = (language ?? "").toLowerCase();
  if (lang === "json") {
    return JSON.stringify(JSON.parse(text), null, 2);
  }
  const dialect = SQL_DIALECTS[lang];
  if (!dialect) return text;
  const { format } = await import("sql-formatter");
  return format(text, {
    language: dialect as never,
    keywordCase: "preserve",
    tabWidth: 2,
    linesBetweenQueries: 1,
  });
}
