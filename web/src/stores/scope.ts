import { reactive, ref, watch } from "vue";
import { defineStore } from "pinia";
import { useStreamChannelsStore } from "./streamChannels";
import { registerSessionCleanup } from "./session";

export const SCOPE_SEPARATOR = ",";
const SCOPE_STORAGE_ROOT = "shellcn:scope:";
export const SCOPE_STORAGE_PREFIX = `${SCOPE_STORAGE_ROOT}v2:`;

// Saved scopes belong to the signed-in user: they are read and written under
// that user's id, so whoever signs in next on this browser never sees them.
const owner = ref("");

export function setScopeOwner(userId: string): void {
  owner.value = userId;
}

export function scopeStorageKey(userId: string, connectionId: string): string {
  return `${SCOPE_STORAGE_PREFIX}${userId}:${connectionId}`;
}

function readStored(connectionId: string): Record<string, string> {
  if (!owner.value) return {};
  try {
    const raw = localStorage.getItem(
      scopeStorageKey(owner.value, connectionId),
    );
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
  if (!owner.value) return;
  try {
    const key = scopeStorageKey(owner.value, connectionId);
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
// session (every saved scope, older formats included) or with the connection
// (for every user).
export function clearStoredScope(connectionId?: string): void {
  const doomed = (key: string): boolean =>
    key.startsWith(SCOPE_STORAGE_ROOT) &&
    (!connectionId || key.endsWith(`:${connectionId}`));
  try {
    const keys: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const key = localStorage.key(i);
      if (key && doomed(key)) keys.push(key);
    }
    for (const key of keys) localStorage.removeItem(key);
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

  // A different user signing in on this page (after an expired session) must
  // not inherit the previous user's filters held in memory.
  watch(
    owner,
    () => {
      for (const id of Object.keys(byConnection)) delete byConnection[id];
    },
    { flush: "sync" },
  );

  registerSessionCleanup("scope", reset);

  return { byConnection, configure, params, key, set, clear, reset };
});
