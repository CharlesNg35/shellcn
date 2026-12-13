import { computed, watch } from "vue";
import { useDocumentVisibility, useIntervalFn } from "@vueuse/core";
import { useConnectionsStore } from "../stores/connections";
import { TRANSPORT_AGENT } from "../types/projection";

export const CATALOG_REVALIDATE_MS = 20000;
export const AGENT_PRESENCE_MS = 15000;

// Keeps the sidebar catalog in step with changes made elsewhere (a rename,
// delete or share by someone else) while the tab is visible. Each check is a
// conditional read that the server answers with an empty 304 when nothing
// changed. Agent reachability is not versioned, so while an agent connection is
// listed the catalog is also re-read in full on its own, faster cadence.
export function useCatalogRefresh(): void {
  const conns = useConnectionsStore();
  const visibility = useDocumentVisibility();
  const visible = computed(() => visibility.value === "visible");
  const hasAgents = computed(() =>
    conns.connections.some((c) => c.transport === TRANSPORT_AGENT),
  );

  // A sibling tab that read the catalog within the period already shared the
  // result, so this tab skips its own request.
  const fresh = (ms: number, full = false) =>
    conns.sharedWithin(ms * 0.9, full);

  function revalidate(): void {
    if (!conns.loaded || fresh(CATALOG_REVALIDATE_MS)) return;
    void conns.revalidate().catch(() => undefined);
  }

  function refreshPresence(): void {
    if (!conns.loaded || fresh(AGENT_PRESENCE_MS, true)) return;
    void conns.refresh().catch(() => undefined);
  }

  const catalog = useIntervalFn(revalidate, CATALOG_REVALIDATE_MS, {
    immediate: false,
  });
  const presence = useIntervalFn(refreshPresence, AGENT_PRESENCE_MS, {
    immediate: false,
  });

  watch(visible, (on) => (on ? catalog.resume() : catalog.pause()), {
    immediate: true,
  });
  watch(
    () => visible.value && hasAgents.value,
    (on) => (on ? presence.resume() : presence.pause()),
    { immediate: true },
  );

  watch(visibility, (now, before) => {
    if (now === "visible" && before === "hidden") revalidate();
  });
}
