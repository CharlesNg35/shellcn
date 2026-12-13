import { computed, type Ref } from "vue";
import { useByteRate } from "@/composables/useByteRate";
import type { RemoteDesktopStats } from "./types";

export interface ConnectionRate {
  // Null until two samples exist.
  bytesPerSecond: number | null;
  width: number;
  height: number;
}

// The session's received throughput and resolution while it is live, for the
// toolbar's readout.
export function useConnectionRate(
  stats: () => RemoteDesktopStats | null,
  live: Ref<boolean>,
) {
  const { rate, measured, samples } = useByteRate(
    () => stats()?.bytesReceived ?? null,
    { active: live },
  );
  return computed<ConnectionRate | null>(() => {
    void samples.value;
    const current = live.value ? stats() : null;
    if (!current) return null;
    return {
      bytesPerSecond: measured.value ? rate.value : null,
      width: current.width,
      height: current.height,
    };
  });
}

export { formatRate } from "@/lib/format";
