import { shallowRef } from "vue";
import { humanize } from "../specialized/objectDetailFormat";

export interface ShownSecret {
  label: string;
  value: string;
}

export interface ShowOnceResult {
  title: string;
  secrets: ShownSecret[];
}

// showOnceResult is the secret an action just created; ShowOnceDialog shows
// it, and closing the dialog drops it for good.
export const showOnceResult = shallowRef<ShowOnceResult | null>(null);

export function closeShowOnce(): void {
  showOnceResult.value = null;
}

type Visit = (obj: Record<string, unknown>, key: string) => void;

function eachAt(node: unknown, parts: string[], visit: Visit): void {
  if (Array.isArray(node)) {
    for (const item of node) eachAt(item, parts, visit);
    return;
  }
  if (!node || typeof node !== "object") return;
  const obj = node as Record<string, unknown>;
  const [head, ...rest] = parts;
  for (const key of Object.keys(obj)) {
    if (key.toLowerCase() !== head.toLowerCase()) continue;
    if (rest.length === 0) visit(obj, key);
    else eachAt(obj[key], rest, visit);
  }
}

// takeShowOnce lifts the show-once secrets out of an action result: it
// returns them with a copy of the result that no longer holds them, so nothing
// downstream (effects, caches, follow-up panels) keeps the value.
export function takeShowOnce(
  result: unknown,
  paths: string[],
): { secrets: ShownSecret[]; rest: unknown } {
  if (!result || typeof result !== "object" || paths.length === 0)
    return { secrets: [], rest: result };
  const rest = structuredClone(result) as Record<string, unknown>;
  const secrets: ShownSecret[] = [];
  for (const path of paths) {
    eachAt(rest, path.split("."), (obj, key) => {
      const value = obj[key];
      if (value !== null && value !== undefined && value !== "") {
        secrets.push({
          label: humanize(key),
          value: typeof value === "string" ? value : JSON.stringify(value),
        });
      }
      delete obj[key];
    });
  }
  return { secrets, rest };
}
