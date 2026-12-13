import { computed, ref, toValue, type MaybeRefOrGetter } from "vue";
import { useConnectionsStore } from "@/stores/connections";
import { useRelativeClock } from "@/panels/shared/useRelativeClock";
import { relativeTime } from "@/panels/shared/timeFormat";
import { PresenceState, useConnectionPresence } from "./useConnectionPresence";

// Values that came from a connection's agent stop being current the moment the
// agent goes offline; panels mark when they last received one so the cells can
// say how old what they still show is.
export function useStaleWhileOffline(connectionId: MaybeRefOrGetter<string>) {
  const conns = useConnectionsStore();
  const { state } = useConnectionPresence(() =>
    conns.byId(toValue(connectionId)),
  );
  const stale = computed(() => state.value === PresenceState.Offline);
  const lastSeen = ref<number | null>(null);
  const now = useRelativeClock(() => stale.value && lastSeen.value !== null);

  const caption = computed(() => {
    if (!stale.value) return undefined;
    if (lastSeen.value === null) return "Last seen —";
    const at = new Date(Math.min(lastSeen.value, now.value.getTime()));
    return `Last seen ${relativeTime(at, now.value)}`;
  });

  function markSeen(at = Date.now()): void {
    lastSeen.value = at;
  }

  return { stale, caption, markSeen };
}
