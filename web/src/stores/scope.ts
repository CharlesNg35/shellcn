import { reactive } from "vue";
import { defineStore } from "pinia";
import { useStreamChannelsStore } from "./streamChannels";
import { registerSessionCleanup } from "./session";

export const SCOPE_SEPARATOR = ",";
export const SCOPE_STORAGE_PREFIX = "shellcn:scope:v1:";

function readStored(connectionId: string): Record<string, string> {
  try {
    const raw = localStorage.getItem(SCOPE_STORAGE_PREFIX + connectionId);
    const parsed: unknown = raw ? JSON.parse(raw) : null;
    if (!parsed || typeof parsed !== "object") return {};
    const out: Record<string, string> = {};
    for (const [k, v] of Object.entries(parsed)) {
      if (typeof v === "string" && v) out[k] = v;
    }
    return out;
  } catch {
    return {};
  }
}

function writeStored(
  connectionId: string,
  values: Record<string, string> | undefined,
): void {
  try {
    const key = SCOPE_STORAGE_PREFIX + connectionId;
    if (values && Object.keys(values).length) {
      localStorage.setItem(key, JSON.stringify(values));
    } else {
      localStorage.removeItem(key);
    }
  } catch {
    // Storage disabled: the scope lasts for this page only.
  }
}

// Scope values name a connection's namespaces or databases, so they go with the
// session or the connection they belong to.
export function clearStoredScope(connectionId?: string): void {
  const prefix = connectionId
    ? SCOPE_STORAGE_PREFIX + connectionId
    : SCOPE_STORAGE_PREFIX;
  try {
    const doomed: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const key = localStorage.key(i);
      if (key && (connectionId ? key === prefix : key.startsWith(prefix))) {
        doomed.push(key);
      }
    }
    for (const key of doomed) localStorage.removeItem(key);
  } catch {
    // Storage disabled: nothing was saved.
  }
}

interface ScopeDefinition {
  param: string;
}

export const useScopeStore = defineStore("scope", () => {
  const byConnection = reactive<Record<string, Record<string, string>>>({});
  const allowed = reactive<Record<string, Record<string, true>>>({});

  function configure(connectionId: string, scope: ScopeDefinition[]): void {
    const next: Record<string, true> = {};
    for (const filter of scope) {
      if (filter.param) next[filter.param] = true;
    }
    allowed[connectionId] = next;
    const current =
      byConnection[connectionId] ?? (byConnection[connectionId] = {});
    for (const param of Object.keys(current)) {
      if (!next[param]) delete current[param];
    }
    for (const [param, value] of Object.entries(readStored(connectionId))) {
      if (next[param] && !current[param]) current[param] = value;
    }
  }

  function params(connectionId: string): Record<string, string> {
    const current = byConnection[connectionId] ?? {};
    const declared = allowed[connectionId] ?? {};
    const out: Record<string, string> = {};
    for (const [param, value] of Object.entries(current)) {
      if (declared[param]) out[param] = value;
    }
    return out;
  }

  function key(connectionId: string): string {
    const current = params(connectionId);
    return Object.keys(current)
      .sort()
      .map(
        (param) =>
          `${encodeURIComponent(param)}=${encodeURIComponent(current[param])}`,
      )
      .join("&");
  }

  function set(connectionId: string, param: string, value: string): void {
    if (!allowed[connectionId]?.[param]) return;
    const previous = byConnection[connectionId]?.[param] ?? "";
    if (previous === value) return;
    const current =
      byConnection[connectionId] ?? (byConnection[connectionId] = {});
    if (value) current[param] = value;
    else delete current[param];
    const stored = readStored(connectionId);
    if (value) stored[param] = value;
    else delete stored[param];
    writeStored(connectionId, stored);
    useStreamChannelsStore().closeForConnection(connectionId);
  }

  function clear(connectionId: string): void {
    delete byConnection[connectionId];
    delete allowed[connectionId];
  }

  function reset(): void {
    for (const id of Object.keys(byConnection)) delete byConnection[id];
    for (const id of Object.keys(allowed)) delete allowed[id];
    clearStoredScope();
  }

  registerSessionCleanup("scope", reset);

  return { byConnection, configure, params, key, set, clear, reset };
});
