import { ref } from "vue";
import { useConnectionsStore } from "@/stores/connections";
import { PanelType, type Tab } from "@/types/projection";

// A connection's file browser another pane can open, to copy or move files
// between connections.
export interface FileBrowserTarget {
  key: string;
  label: string;
  // The protocol's title, so same-named connections can be told apart.
  protocol: string;
  connectionId: string;
  tab: Tab;
}

// Lists the file browsers of the user's connections, read from each plugin's
// projection; loaded on demand since it fetches one projection per protocol.
export function useFileBrowserTargets() {
  const store = useConnectionsStore();
  const targets = ref<FileBrowserTarget[]>([]);
  const loading = ref(false);

  async function load(): Promise<void> {
    loading.value = true;
    try {
      const list: FileBrowserTarget[] = [];
      const protocols = [...new Set(store.connections.map((c) => c.protocol))];
      const projections = new Map(
        await Promise.all(
          protocols.map(async (p) => {
            const proj = await store.projection(p).catch(() => undefined);
            return [p, proj] as const;
          }),
        ),
      );
      for (const c of store.connections) {
        const tabs = (projections.get(c.protocol)?.tabs ?? []).filter(
          (t) => t.panel === PanelType.FileBrowser && t.source,
        );
        for (const tab of tabs)
          list.push({
            key: `${c.id}|${tab.key}`,
            label: tabs.length > 1 ? `${c.name} · ${tab.label}` : c.name,
            protocol: projections.get(c.protocol)?.title ?? c.protocol,
            connectionId: c.id,
            tab,
          });
      }
      targets.value = list.sort((a, b) => a.label.localeCompare(b.label));
    } finally {
      loading.value = false;
    }
  }

  return { targets, loading, load };
}
