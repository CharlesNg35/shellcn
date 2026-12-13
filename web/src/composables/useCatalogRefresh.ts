import { computed, watch } from "vue";
import { useDocumentVisibility, useIntervalFn } from "@vueuse/core";
import { useConnectionsStore } from "../stores/connections";
import { TRANSPORT_AGENT } from "../types/projection";

export const CATALOG_REFRESH_MS = 15000;

// Keeps the sidebar catalog current without polling an idle workspace. Session
// presence is tracked client-side by the keepalive, so the catalog only changes
// underneath us when an agent tunnel comes or goes (polled while one is listed)
// or someone else edits it (caught when the tab is shown again).
export function useCatalogRefresh(): void {
  const conns = useConnectionsStore();
  const visibility = useDocumentVisibility();
  const hasAgents = computed(() =>
    conns.connections.some((c) => c.transport === TRANSPORT_AGENT),
  );

  function refresh(): void {
    if (conns.loaded) void conns.refresh().catch(() => undefined);
  }

  const { pause, resume } = useIntervalFn(refresh, CATALOG_REFRESH_MS, {
    immediate: false,
  });

  watch(
    () => visibility.value === "visible" && hasAgents.value,
    (poll) => (poll ? resume() : pause()),
    { immediate: true },
  );

  watch(visibility, (now, before) => {
    if (now === "visible" && before === "hidden") refresh();
  });
}
