import { watch } from "vue";
import { useAuthStore } from "../stores/auth";
import { useWorkspaceStore } from "../stores/workspace";
import { useUserStorage } from "./useUserStorage";

const MAX_RECENT = 12;

// Recently opened connections of the signed-in user, kept across reloads.
export function useRecentConnections() {
  const auth = useAuthStore();
  const ws = useWorkspaceStore();
  const ids = useUserStorage<string[]>("recent-connections", [], {
    key: "shellcn:recent-connections",
    read: (value, userId) => {
      const own = (value as Record<string, unknown> | null)?.[userId];
      return Array.isArray(own) ? (own as string[]) : undefined;
    },
  });

  function remember(id: string): void {
    if (!auth.user) return;
    ids.value = [id, ...ids.value.filter((x) => x !== id)].slice(0, MAX_RECENT);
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
