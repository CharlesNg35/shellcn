import { computed, toValue, watch, type MaybeRefOrGetter } from "vue";
import {
  ConnLiveState,
  useConnectionStatusStore,
} from "../stores/connectionStatus";
import { useWorkspaceStore } from "../stores/workspace";
import { useConnectionsStore } from "../stores/connections";
import { connectErrorView } from "../panels/connect/connectError";
import { ConnectionStatus, type ConnectionSummary } from "../types/projection";

export const PresenceState = {
  Offline: "offline",
  Error: "error",
  Connecting: "connecting",
  Connected: "connected",
  Idle: "idle",
} as const;
export type PresenceState = (typeof PresenceState)[keyof typeof PresenceState];

// One reading of a connection's state for every indicator that shows it: agent
// reachability first, then the pooled session's keepalive/HTTP health.
export function useConnectionPresence(
  connection: MaybeRefOrGetter<ConnectionSummary | undefined>,
) {
  const ws = useWorkspaceStore();
  const live = useConnectionStatusStore();

  const state = computed<PresenceState>(() => {
    const c = toValue(connection);
    if (!c) return PresenceState.Idle;
    if (c.status === ConnectionStatus.Offline) return PresenceState.Offline;
    const current = live.get(c.id)?.state;
    if (current === ConnLiveState.Error) return PresenceState.Error;
    if (!ws.isConnected(c.id)) return PresenceState.Idle;
    if (current === ConnLiveState.Connected) return PresenceState.Connected;
    return PresenceState.Connecting;
  });

  const dotClass = computed(() => {
    switch (state.value) {
      case PresenceState.Connected:
        return "bg-emerald-400";
      case PresenceState.Connecting:
        return "bg-amber-400 motion-safe:animate-pulse";
      case PresenceState.Error:
      case PresenceState.Offline:
        return "bg-rose-400";
      default:
        return "bg-surface-300 dark:bg-surface-600";
    }
  });

  const label = computed(() => {
    switch (state.value) {
      case PresenceState.Connected:
        return "Connected";
      case PresenceState.Connecting:
        return "Connecting…";
      case PresenceState.Error: {
        const c = toValue(connection);
        const failure = c ? live.get(c.id) : undefined;
        return connectErrorView(failure?.reason ?? "", failure?.cause).title;
      }
      case PresenceState.Offline:
        return "Agent offline";
      default:
        return "Idle";
    }
  });

  return { state, dotClass, label };
}

// Runs fn when a connection's agent comes back, so anything waiting out a
// backoff for it can retry at once instead of trailing the presence dots.
export function onConnectionRecovered(
  connectionId: MaybeRefOrGetter<string>,
  fn: () => void,
): void {
  const conns = useConnectionsStore();
  const { state } = useConnectionPresence(() =>
    conns.byId(toValue(connectionId)),
  );
  watch(state, (next, prev) => {
    if (prev === PresenceState.Offline && next !== PresenceState.Offline) fn();
  });
}
