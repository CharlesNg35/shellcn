import { watch, type Ref } from "vue";
import { useDocumentVisibility, useIntervalFn, useNow } from "@vueuse/core";
import { usePanelActive } from "@/composables/panelLifecycle";

// A shared, coarse clock for "3 hours ago" labels: one timer per panel, and
// only while the panel is on screen and actually shows a time.
export function useRelativeClock(
  enabled: () => boolean,
  intervalMs = 30_000,
): Readonly<Ref<Date>> {
  const { now, pause, resume } = useNow({
    controls: true,
    scheduler: (cb) => useIntervalFn(cb, intervalMs, { immediate: false }),
  });
  const active = usePanelActive();
  const visibility = useDocumentVisibility();
  watch(
    () => enabled() && active.value && visibility.value === "visible",
    (on) => {
      if (!on) {
        pause();
        return;
      }
      now.value = new Date();
      resume();
    },
    { immediate: true },
  );
  return now;
}
