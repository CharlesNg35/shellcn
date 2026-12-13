export type SqlEngine = "postgres" | "mysql";

export interface SqlTable {
  engine: SqlEngine;
  name: string;
}

function quote(engine: SqlEngine, name: string): string {
  return engine === "postgres"
    ? `"${name.replaceAll('"', '""')}"`
    : `\`${name.replaceAll("`", "``")}\``;
}

// dropStatement drops every table, children first, and tolerates tables the
// spec never got to create or already dropped through the UI.
export function dropStatement(engine: SqlEngine, names: string[]): string {
  const list = [...names]
    .reverse()
    .map((n) => quote(engine, n))
    .join(", ");
  return engine === "postgres"
    ? `DROP TABLE IF EXISTS ${list} CASCADE`
    : `DROP TABLE IF EXISTS ${list}`;
}
