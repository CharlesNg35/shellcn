import { defineStore } from "pinia";
import { ref } from "vue";
import { registerSessionCleanup } from "./session";

// Live subscriptions that gave up for good, per close scope (a workbench view,
// dock item or dialog), so the host's tab stops reading as live.
export const useEndedWatchesStore = defineStore("endedWatches", () => {
  const ended = ref<Record<string, Record<string, string>>>({});

  function set(scope: string, watchId: string, reason: string | null): void {
    const current = { ...(ended.value[scope] ?? {}) };
    if (reason) current[watchId] = reason;
    else delete current[watchId];
    const next = { ...ended.value };
    if (Object.keys(current).length) next[scope] = current;
    else delete next[scope];
    ended.value = next;
  }

  function isEnded(scope: string): boolean {
    return Boolean(ended.value[scope]);
  }

  function reset(): void {
    ended.value = {};
  }

  registerSessionCleanup("endedWatches", reset);

  return { ended, set, isEnded, reset };
});
