import { useConfirm } from "primevue/useconfirm";
import {
  inject,
  onBeforeUnmount,
  provide,
  watch,
  type InjectionKey,
} from "vue";
import {
  closeScope,
  scopeConnection,
  useCloseGuardsStore,
} from "@/stores/closeGuards";
import { useDockStore, type DockItem } from "@/stores/dock";

type ScopeGetter = () => string | null;

export const closeScopeKey: InjectionKey<ScopeGetter> = Symbol("closeScope");

// Marks the panels below as living in the closable host `scope`; without a
// scope of its own a host keeps the enclosing one's.
export function provideCloseScope(
  scope: () => string | null | undefined,
): void {
  const parent = inject(closeScopeKey, null);
  provide(closeScopeKey, () => scope() || parent?.() || null);
}

const DIRTY_REASON = "This tab has unsaved changes.";

let nextGuardId = 0;

// Registers why the enclosing host should not close silently. `reason` returns
// a message, true for plain unsaved changes, or a falsy value while closing is
// harmless. Any panel can call it; outside a closable host it does nothing.
export function useCloseGuard(
  reason: () => string | boolean | null | undefined,
): void {
  const scope = inject(closeScopeKey, null);
  if (!scope) return;
  const store = useCloseGuardsStore();
  nextGuardId += 1;
  const guardId = `guard-${nextGuardId}`;
  const message = () => {
    const r = reason();
    return r === true ? DIRTY_REASON : r || null;
  };
  watch(
    () => [scope(), message()] as const,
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

export interface CloseConfirmOptions {
  header?: string;
  acceptLabel?: string;
}

// Returns confirmClose(scopes, close): runs close at once when nothing objects,
// otherwise after the user confirms. Resolves whether it closed.
export function useCloseConfirm() {
  let confirm: ReturnType<typeof useConfirm> | null = null;
  try {
    confirm = useConfirm();
  } catch {
    confirm = null;
  }

  return function confirmClose(
    scopes: string | string[],
    close: () => void | Promise<void>,
    options: CloseConfirmOptions = {},
  ): Promise<boolean> {
    return confirmReasons(
      useCloseGuardsStore().reasonsFor(scopes),
      close,
      options,
    );
  };

  async function confirmReasons(
    reasons: string[],
    close: () => void | Promise<void>,
    options: CloseConfirmOptions,
  ): Promise<boolean> {
    if (reasons.length) {
      const accepted = await ask(reasons.join(" "), options);
      if (!accepted) return false;
    }
    await close();
    return true;
  }

  function ask(message: string, options: CloseConfirmOptions) {
    if (!confirm) return Promise.resolve(window.confirm(message));
    const require = confirm.require;
    return new Promise<boolean>((resolve) => {
      require({
        header: options.header ?? "Close this tab?",
        message,
        defaultFocus: "reject",
        rejectProps: { label: "Keep open", severity: "secondary", text: true },
        acceptProps: {
          label: options.acceptLabel ?? "Close tab",
          severity: "danger",
        },
        accept: () => resolve(true),
        reject: () => resolve(false),
        onHide: () => resolve(false),
      });
    });
  }
}

// Confirms before disconnecting a connection whose hosts hold guarded work.
export function useDisconnectConfirm() {
  const store = useCloseGuardsStore();
  const confirmClose = useCloseConfirm();
  return function confirmDisconnect(
    connectionId: string,
    disconnect: () => void | Promise<void>,
  ): Promise<boolean> {
    const scopes = Object.keys(store.reasons).filter(
      (s) => scopeConnection(s) === connectionId,
    );
    return confirmClose(scopes, disconnect, {
      header: "Disconnect with unsaved work?",
      acceptLabel: "Disconnect",
    });
  };
}

// Confirms before signing out while any connection holds guarded work.
export function useSignOutConfirm() {
  const store = useCloseGuardsStore();
  const confirmClose = useCloseConfirm();
  return function confirmSignOut(
    signOut: () => void | Promise<void>,
  ): Promise<boolean> {
    return confirmClose(Object.keys(store.reasons), signOut, {
      header: "Sign out with unsaved work?",
      acceptLabel: "Sign out",
    });
  };
}

// Opens a dock dialog, asking first when it would replace a guarded one.
export function useDialogOpener() {
  const confirmClose = useCloseConfirm();
  return function openDialog(
    connectionId: string,
    item: DockItem,
  ): Promise<boolean> {
    const dock = useDockStore();
    if (!dock.state(connectionId).dialog) {
      dock.openDialog(connectionId, item);
      return Promise.resolve(true);
    }
    return confirmClose(closeScope("dialog", connectionId, "dialog"), () =>
      dock.openDialog(connectionId, item),
    );
  };
}
