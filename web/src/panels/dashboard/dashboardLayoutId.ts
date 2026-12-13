import { computed, toValue, type MaybeRefOrGetter } from "vue";
import { useConnectionsStore } from "@/stores/connections";
import type { DashboardCell } from "@/types/projection";

// One arrangement per dashboard definition: the same dashboard on every
// connection of a protocol (and every resource of a kind) shares it.
export function useDashboardLayoutId(
  connectionId: MaybeRefOrGetter<string>,
  resourceKind: MaybeRefOrGetter<string | null>,
  cells: MaybeRefOrGetter<DashboardCell[]>,
) {
  const connections = useConnectionsStore();
  return computed(() => {
    const protocol = connections.byId(toValue(connectionId))?.protocol;
    const keys = toValue(cells).map((c) => c.key);
    if (!protocol || !keys.length) return null;
    return [protocol, toValue(resourceKind) ?? "", ...keys].join(":");
  });
}
