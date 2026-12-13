import { ref, watch, type Ref } from "vue";
import { useIntervalFn } from "@vueuse/core";
import type { RemoteDesktopStats } from "./types";

export interface ConnectionRate {
  bytesPerSecond: number;
  width: number;
  height: number;
}

// Samples the session's received byte count once a second while it is live,
// for the toolbar's throughput and resolution readout.
export function useConnectionRate(
  stats: () => RemoteDesktopStats | null,
  live: Ref<boolean>,
) {
  const rate = ref<ConnectionRate | null>(null);
  let last: { bytes: number; at: number } | null = null;

  function sample(): void {
    const current = stats();
    if (!current) {
      rate.value = null;
      last = null;
      return;
    }
    const now = performance.now();
    const elapsed = last ? (now - last.at) / 1000 : 0;
    const delta = last ? current.bytesReceived - last.bytes : 0;
    rate.value = {
      bytesPerSecond: elapsed > 0 ? Math.max(0, delta / elapsed) : 0,
      width: current.width,
      height: current.height,
    };
    last = { bytes: current.bytesReceived, at: now };
  }

  const { pause, resume } = useIntervalFn(sample, 1000, { immediate: false });
  watch(
    live,
    (on) => {
      last = null;
      if (on) {
        sample();
        resume();
      } else {
        pause();
        rate.value = null;
      }
    },
    { immediate: true },
  );

  return rate;
}

export function formatRate(bytesPerSecond: number): string {
  if (bytesPerSecond < 1024) return `${Math.round(bytesPerSecond)} B/s`;
  if (bytesPerSecond < 1024 * 1024)
    return `${(bytesPerSecond / 1024).toFixed(1)} kB/s`;
  return `${(bytesPerSecond / 1024 / 1024).toFixed(1)} MB/s`;
}
