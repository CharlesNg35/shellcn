import { defineStore } from "pinia";
import { ref } from "vue";
import { registerSessionCleanup } from "./session";

export type CloseScopeKind = "view" | "dock" | "dialog" | "tab";

// The scope of one closable host (a workbench view, dock item, dialog or
// top-level tab) of a connection. Hosts and stores build it the same way.
export function closeScope(
  kind: CloseScopeKind,
  connectionId: string,
  id: string,
): string {
  return `${kind}:${connectionId}:${id}`;
}

export function scopeConnection(scope: string): string {
  return scope.split(":")[1] ?? "";
}

// scopeDockItem is the dock item a "dock" scope names, else null.
export function scopeDockItem(
  scope: string,
): { connectionId: string; itemId: string } | null {
  const [kind, connectionId, ...rest] = scope.split(":");
  return kind === "dock" && connectionId && rest.length
    ? { connectionId, itemId: rest.join(":") }
    : null;
}

// Reasons a host must not close silently, per scope: a panel inside registers
// one (an open transaction, unsaved edits) and every close path consults it,
// whether the user closes the tab, a tab cap or preview replacement would drop
// it, or the connection is disconnected.
export const useCloseGuardsStore = defineStore("closeGuards", () => {
  const reasons = ref<Record<string, Record<string, string>>>({});

  function set(scope: string, guardId: string, reason: string | null): void {
    const current = { ...(reasons.value[scope] ?? {}) };
    if (reason) current[guardId] = reason;
    else delete current[guardId];
    const next = { ...reasons.value };
    if (Object.keys(current).length) next[scope] = current;
    else delete next[scope];
    reasons.value = next;
  }

  function reasonsFor(scopes: string | string[]): string[] {
    const list = Array.isArray(scopes) ? scopes : [scopes];
    return [
      ...new Set(list.flatMap((s) => Object.values(reasons.value[s] ?? {}))),
    ];
  }

  function isGuarded(scope: string): boolean {
    return Boolean(reasons.value[scope]);
  }

  function reasonsForConnection(connectionId: string): string[] {
    return reasonsFor(
      Object.keys(reasons.value).filter(
        (s) => scopeConnection(s) === connectionId,
      ),
    );
  }

  function reset(): void {
    reasons.value = {};
  }

  registerSessionCleanup("closeGuards", reset);

  return {
    reasons,
    set,
    reasonsFor,
    isGuarded,
    reasonsForConnection,
    reset,
  };
});
