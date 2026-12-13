import { computed, ref } from "vue";
import { useLocalStorage } from "@vueuse/core";

const CHOICES_MS = [2_000, 5_000, 10_000, 30_000, 60_000];

export function refreshChoices(defaultMs: number): number[] {
  return [...new Set([...CHOICES_MS, defaultMs])].sort((a, b) => a - b);
}

export function formatInterval(ms: number): string {
  return ms >= 60_000 && ms % 60_000 === 0
    ? `${ms / 60_000} min`
    : `${Math.round(ms / 100) / 10} s`;
}

// A refreshing table's cadence: the manifest's default until the user picks
// another (remembered per route), and a pause that holds until resumed or the
// panel is reopened, so a long value can be read without the page replacing it.
export function useAutoRefresh(defaultMs: () => number, key: () => string) {
  const chosen = useLocalStorage<Record<string, number>>(
    "shellcn:table-refresh",
    {},
    { flush: "sync" },
  );
  const paused = ref(false);
  const configured = computed(() => defaultMs() > 0);
  const everyMs = computed(() =>
    configured.value ? (chosen.value[key()] ?? defaultMs()) : 0,
  );
  const intervalMs = computed(() => (paused.value ? 0 : everyMs.value));
  const choices = computed(() =>
    configured.value ? refreshChoices(defaultMs()) : [],
  );

  function choose(ms: number): void {
    chosen.value = { ...chosen.value, [key()]: ms };
    paused.value = false;
  }

  return {
    configured,
    everyMs,
    intervalMs,
    choices,
    paused,
    choose,
    togglePause: () => {
      paused.value = !paused.value;
    },
  };
}
