import { defineStore } from "pinia";
import { useConfirm } from "primevue/useconfirm";
import {
  inject,
  onBeforeUnmount,
  provide,
  ref,
  watch,
  type InjectionKey,
} from "vue";
import { registerSessionCleanup } from "@/stores/session";

type ScopeGetter = () => string | null;

export const closeScopeKey: InjectionKey<ScopeGetter> = Symbol("closeScope");

// Reasons a closable tab must not close silently, per tab scope: a panel inside
// the tab registers one (an open transaction, unsaved edits) and the tab strip
// asks before closing it.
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

  function reasonsFor(scope: string): string[] {
    return [...new Set(Object.values(reasons.value[scope] ?? {}))];
  }

  function reset(): void {
    reasons.value = {};
  }

  registerSessionCleanup("closeGuards", reset);

  return { reasons, set, reasonsFor, reset };
});

// Marks the panels below as living in the closable tab `scope`; without a
// scope of its own a host keeps the enclosing tab's.
export function provideCloseScope(
  scope: () => string | null | undefined,
): void {
  const parent = inject(closeScopeKey, null);
  provide(closeScopeKey, () => scope() || parent?.() || null);
}

let nextGuardId = 0;

// Registers why the enclosing tab should not close silently; `reason` returns
// null while closing is harmless.
export function useCloseGuard(reason: () => string | null): void {
  const scope = inject(closeScopeKey, null);
  if (!scope) return;
  const store = useCloseGuardsStore();
  nextGuardId += 1;
  const guardId = `guard-${nextGuardId}`;
  watch(
    () => [scope(), reason()] as const,
    ([nextScope, nextReason], previous) => {
      const [prevScope] = previous ?? [null];
      if (prevScope && prevScope !== nextScope)
        store.set(prevScope, guardId, null);
      if (nextScope) store.set(nextScope, guardId, nextReason);
    },
    { immediate: true },
  );
  onBeforeUnmount(() => {
    const current = scope();
    if (current) store.set(current, guardId, null);
  });
}

export function useCloseConfirm() {
  const store = useCloseGuardsStore();
  let confirm: ReturnType<typeof useConfirm> | null = null;
  try {
    confirm = useConfirm();
  } catch {
    confirm = null;
  }

  return function confirmClose(scope: string, close: () => void): void {
    const reasons = store.reasonsFor(scope);
    if (!reasons.length) {
      close();
      return;
    }
    const message = reasons.join(" ");
    if (!confirm) {
      if (window.confirm(message)) close();
      return;
    }
    confirm.require({
      header: "Close this tab?",
      message,
      rejectProps: { label: "Keep open", severity: "secondary", text: true },
      acceptProps: { label: "Close tab", severity: "danger" },
      accept: close,
    });
  };
}
