import { getCurrentInstance, inject, onBeforeUnmount, watch } from "vue";
import { useEndedWatchesStore } from "@/stores/endedWatches";
import { closeScopeKey } from "./closeGuard";

let nextWatchId = 0;

// Reports a live subscription that ended (`reason` non-null) to the enclosing
// closable host, whose tab then stops reading as live. Outside a host it does
// nothing.
export function useReportWatchEnded(reason: () => string | null): void {
  if (!getCurrentInstance()) return;
  const scope = inject(closeScopeKey, null);
  if (!scope) return;
  const store = useEndedWatchesStore();
  nextWatchId += 1;
  const watchId = `watch-${nextWatchId}`;
  watch(
    () => [scope(), reason()] as const,
    ([nextScope, nextReason], previous) => {
      const [prevScope] = previous ?? [null];
      if (prevScope && prevScope !== nextScope)
        store.set(prevScope, watchId, null);
      if (nextScope) store.set(nextScope, watchId, nextReason);
    },
    { immediate: true },
  );
  onBeforeUnmount(() => {
    const current = scope();
    if (current) store.set(current, watchId, null);
  });
}
