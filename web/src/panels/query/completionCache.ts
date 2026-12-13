import type { CompletionCatalog } from "@/types/completion";

// Catalogs are shared by every console of a connection and scope, so opening
// another tab on the same database completes at once without a request. A
// run that changes the schema invalidates them.
const TTL_MS = 5 * 60_000;
const MAX_ENTRIES = 32;

interface Entry {
  at: number;
  catalog: Promise<CompletionCatalog>;
}

const entries = new Map<string, Entry>();

export function catalogKey(
  connectionId: string,
  routeId: string,
  params: Record<string, string>,
): string {
  const sorted = Object.keys(params)
    .sort()
    .map((k) => `${k}=${params[k]}`);
  return [connectionId, routeId, ...sorted].join("\u0000");
}

export function cachedCatalog(
  key: string,
  load: () => Promise<CompletionCatalog>,
  now = Date.now(),
): Promise<CompletionCatalog> {
  const hit = entries.get(key);
  if (hit && now - hit.at < TTL_MS) {
    entries.delete(key);
    entries.set(key, hit);
    return hit.catalog;
  }
  const catalog = load().catch((e: unknown) => {
    entries.delete(key);
    throw e;
  });
  entries.set(key, { at: now, catalog });
  while (entries.size > MAX_ENTRIES) {
    entries.delete(entries.keys().next().value!);
  }
  return catalog;
}

// forgetCatalogs drops a connection's catalogs (every one when no id).
export function forgetCatalogs(connectionId?: string): void {
  for (const key of [...entries.keys()]) {
    if (!connectionId || key.startsWith(`${connectionId}\u0000`)) {
      entries.delete(key);
    }
  }
}

const SCHEMA_CHANGE =
  /^\s*(create|alter|drop|rename|truncate|comment\s+on|db\.\S+\.(drop|rename)|db\.(create|drop))/i;

// changesSchema reports statements after which the catalog is stale.
export function changesSchema(statements: (string | undefined)[]): boolean {
  return statements.some((s) => s !== undefined && SCHEMA_CHANGE.test(s));
}
