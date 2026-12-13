import { computed, watch } from "vue";
import { useStorage } from "@vueuse/core";
import { useAuthStore } from "../stores/auth";
import { useWorkspaceStore } from "../stores/workspace";

const MAX_RECENT = 12;

// Recently opened connections, per user and kept across reloads.
export function useRecentConnections() {
  const auth = useAuthStore();
  const ws = useWorkspaceStore();
  const store = useStorage<Record<string, string[]>>(
    "shellcn:recent-connections",
    {},
  );
  const userKey = computed(() => auth.user?.id ?? "");
  const ids = computed(() => store.value[userKey.value] ?? []);

  function remember(id: string): void {
    if (!userKey.value) return;
    const next = [id, ...ids.value.filter((x) => x !== id)].slice(
      0,
      MAX_RECENT,
    );
    store.value = { ...store.value, [userKey.value]: next };
  }

  return { ids, remember, track: () => trackWorkspace(ws, remember) };
}

function trackWorkspace(
  ws: ReturnType<typeof useWorkspaceStore>,
  remember: (id: string) => void,
): void {
  watch(
    () => ws.activeConnectionId,
    (id) => {
      if (id) remember(id);
    },
    { immediate: true },
  );
}
