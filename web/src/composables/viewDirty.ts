import { inject, onScopeDispose, provide, type InjectionKey } from "vue";
import { useDirtyGuard } from "@/panels/shared/useDirtyGuard";

type DirtyCheck = () => boolean;

interface ViewDirtyRegistry {
  register: (check: DirtyCheck) => () => void;
}

const viewDirtyKey: InjectionKey<ViewDirtyRegistry> = Symbol("viewDirty");

// Lets a tab host (workspace tabs, dock) ask before closing a view whose form
// holds unsaved changes. A view is created only while it is the active one, so
// a check registers under the key that is active at that moment.
export function provideViewDirty(activeKey: () => string | null | undefined): {
  closeGuarded: (key: string, close: () => void) => Promise<boolean>;
  isDirty: (key: string) => boolean;
} {
  const checks = new Map<string, Set<DirtyCheck>>();
  provide(viewDirtyKey, {
    register(check) {
      const key = activeKey();
      if (!key) return () => {};
      const set = checks.get(key) ?? new Set<DirtyCheck>();
      checks.set(key, set);
      set.add(check);
      return () => {
        set.delete(check);
        if (!set.size) checks.delete(key);
      };
    },
  });

  const isDirty = (key: string) =>
    [...(checks.get(key) ?? [])].some((c) => c());

  let closing: string | null = null;
  const { confirmBeforeDiscard } = useDirtyGuard({
    isDirty: () => closing !== null && isDirty(closing),
    header: "Close this tab?",
    message: "It has unsaved changes that will be lost.",
    acceptLabel: "Close and discard",
  });

  async function closeGuarded(key: string, close: () => void) {
    closing = key;
    try {
      return await confirmBeforeDiscard(close);
    } finally {
      closing = null;
    }
  }
  return { closeGuarded, isDirty };
}

export function useViewDirty(check: DirtyCheck): void {
  const registry = inject(viewDirtyKey, null);
  if (!registry) return;
  onScopeDispose(registry.register(check));
}
