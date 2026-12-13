import { computed, ref, type Ref } from "vue";
import { useIntervalFn } from "@vueuse/core";
import { formatDurationSeconds, formatRate } from "@/lib/format";
import { isActive, type Transfer } from "./types";

const SAMPLE_MS = 1000;
// Weight of the newest sample: smooth enough not to jitter, quick enough to
// follow a link that speeds up or stalls.
const SMOOTHING = 0.3;

// Throughput and time left for the transfers still moving, sampled once a
// second from the bytes they report.
export function useTransferRate(items: Ref<Transfer[]>) {
  const rate = ref(0);
  let last: { at: number; moved: number } | null = null;

  const progress = computed(() => {
    let size = 0;
    let moved = 0;
    for (const t of items.value) {
      if (!isActive(t)) continue;
      size += t.size;
      moved += Math.min(t.loaded, t.size);
    }
    return { size, moved };
  });

  function sample(now = performance.now()): void {
    const { moved, size } = progress.value;
    if (!size) {
      rate.value = 0;
      last = null;
      return;
    }
    if (last && now > last.at) {
      const delta = Math.max(0, moved - last.moved);
      const current = (delta * 1000) / (now - last.at);
      rate.value = rate.value
        ? rate.value * (1 - SMOOTHING) + current * SMOOTHING
        : current;
    }
    last = { at: now, moved };
  }

  useIntervalFn(() => sample(), SAMPLE_MS);

  const percent = computed(() => {
    const { size, moved } = progress.value;
    return size > 0 ? Math.round((moved / size) * 100) : 0;
  });
  const speed = computed(() => (rate.value > 0 ? formatRate(rate.value) : ""));
  const eta = computed(() => {
    const { size, moved } = progress.value;
    if (rate.value <= 0 || size <= moved) return "";
    return `${formatDurationSeconds((size - moved) / rate.value)} left`;
  });

  return { percent, speed, eta, sample };
}
