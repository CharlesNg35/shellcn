import { readonly, ref, type Component, type Ref } from "vue";
import * as coreIcons from "./lucideCoreIcons";

export const FALLBACK_ICON = "circle";

type Loader = () => Promise<Component>;

const resolved = new Map<string, Component>(
  Object.entries(coreIcons as Record<string, Component>),
);
const pending = new Map<string, Promise<Component | undefined>>();
let loaders: Promise<Map<string, Loader>> | undefined;
let aliases: Promise<Map<string, string>> | undefined;

// Any non-alphanumeric separator splits segments; numeric suffixes are kept
// (e.g. "trash-2" → "Trash2"), and an already-PascalCase name passes through.
export function toPascalCase(name: string): string {
  return name
    .split(/[^a-zA-Z0-9]+/)
    .filter(Boolean)
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join("");
}

// Renamed and suffixed names ("Edit", "TerminalIcon") resolve through Lucide's
// own export table, fetched only the first time a name misses.
function loadAliases(): Promise<Map<string, string>> {
  aliases ??= import("@lucide/vue/dist/esm/lucide-vue.mjs?raw").then(
    ({ default: source }) => {
      const table = new Map<string, string>();
      for (const [, names, file] of source.matchAll(
        /export \{([^}]*)\} from '\.\/icons\/([a-z0-9-]+)\.mjs'/g,
      )) {
        for (const [, name] of names.matchAll(/default as (\w+)/g)) {
          table.set(name, toPascalCase(file));
        }
      }
      return table;
    },
  );
  aliases.catch(() => (aliases = undefined));
  return aliases;
}

function loadLoaders(): Promise<Map<string, Loader>> {
  loaders ??= import("./lucideIconLoaders").then(({ iconModules }) => {
    const table = new Map<string, Loader>();
    for (const [path, load] of Object.entries(iconModules)) {
      const file = path.slice(path.lastIndexOf("/") + 1, -".mjs".length);
      if (file !== "index") table.set(toPascalCase(file), load);
    }
    return table;
  });
  // A failed fetch (a flaky network, or a redeploy that renamed the chunk) must
  // not stick for the session: the next icon request tries again.
  loaders.catch(() => (loaders = undefined));
  return loaders;
}

async function findLoader(key: string): Promise<Loader | undefined> {
  const table = await loadLoaders();
  const direct = table.get(key);
  if (direct) return direct;
  const canonical = (await loadAliases()).get(key);
  return canonical ? table.get(canonical) : undefined;
}

// Returns the icon when it is bundled or already fetched, without waiting.
export function cachedLucideIcon(name?: string | null): Component | undefined {
  return resolved.get(toPascalCase((name ?? "").trim()));
}

// Fetches an icon by any-cased Lucide name; undefined for an unknown name.
export function loadLucideIcon(
  name?: string | null,
): Promise<Component | undefined> {
  const key = toPascalCase((name ?? "").trim());
  const hit = resolved.get(key);
  if (hit) return Promise.resolve(hit);
  if (!key) return Promise.resolve(undefined);
  let request = pending.get(key);
  if (!request) {
    request = findLoader(key)
      .then((load) => load?.())
      .then((component) => {
        if (component) resolved.set(key, component);
        return component;
      })
      .catch(() => undefined)
      .finally(() => pending.delete(key));
    pending.set(key, request);
  }
  return request;
}

export async function iconExists(name: string): Promise<boolean> {
  return (await loadLucideIcon(name)) !== undefined;
}

export const fallbackIcon: Component = resolved.get(
  toPascalCase(FALLBACK_ICON),
)!;

const onlineCount = ref(0);
let watchingOnline = false;

// Counts the browser's returns online through one listener for the whole app,
// so icons that fell back while offline can fetch again without each icon
// adding a window listener of its own.
export function onlineReturns(): Readonly<Ref<number>> {
  if (!watchingOnline && typeof window !== "undefined") {
    window.addEventListener("online", () => onlineCount.value++);
    watchingOnline = true;
  }
  return readonly(onlineCount);
}
