import { onScopeDispose, watch } from "vue";
import { useRouter } from "vue-router";
import { onConnectionGone } from "../api/client";
import { useConnectionSessionsStore } from "../stores/connectionSessions";
import { useConnectionsStore } from "../stores/connections";
import { clearStoredScope } from "../stores/scope";
import { useWorkspaceStore } from "../stores/workspace";
import { useNotify } from "./useNotify";

export const CONNECTION_GONE_SUMMARY = "Connection unavailable";
export const CONNECTION_GONE_DETAIL =
  "This connection was deleted or you no longer have access.";

// Reacts once per connection to it disappearing for this user, whether a
// request to it is refused as gone or the catalog stops listing it while it is
// open or live: its live state is dropped, the catalog re-read, the user taken
// home if they were in it, and told why.
export function useConnectionGone(): void {
  const conns = useConnectionsStore();
  const sessions = useConnectionSessionsStore();
  const ws = useWorkspaceStore();
  const router = useRouter();
  const notify = useNotify();
  const handled = new Set<string>();

  function openConnectionId(): string | undefined {
    const route = router.currentRoute.value;
    return route.name === "connection" ? String(route.params.id) : undefined;
  }

  async function handle(id: string, reread: boolean): Promise<void> {
    if (handled.has(id)) return;
    handled.add(id);
    sessions.forget(id);
    clearStoredScope(id);
    if (reread) await conns.refresh().catch(() => undefined);
    if (openConnectionId() === id) await router.push({ name: "home" });
    notify.warn(CONNECTION_GONE_SUMMARY, CONNECTION_GONE_DETAIL);
  }

  const stop = onConnectionGone((id) => void handle(id, true));
  onScopeDispose(stop);

  watch(
    () => conns.connections.map((c) => c.id),
    (next, prev) => {
      // A sign-out empties the catalog; nothing was taken away.
      if (!conns.loaded) {
        handled.clear();
        return;
      }
      const listed = new Set(next);
      for (const id of handled) if (listed.has(id)) handled.delete(id);
      for (const id of prev ?? []) {
        if (listed.has(id)) continue;
        if (ws.isConnected(id) || openConnectionId() === id)
          void handle(id, false);
      }
    },
  );
}
