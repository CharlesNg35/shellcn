import { computed, type Ref } from "vue";
import { useByteRate } from "@/composables/useByteRate";
import { formatDurationSeconds, formatRate } from "@/lib/format";
import { isActive, type Transfer } from "./types";

// Weight of the newest sample: smooth enough not to jitter, quick enough to
// follow a link that speeds up or stalls.
const SMOOTHING = 0.3;

// Throughput and time left for the transfers still moving, sampled once a
// second from the bytes they report.
export function useTransferRate(items: Ref<Transfer[]>) {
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

  const { rate, sample } = useByteRate(
    () => (progress.value.size ? progress.value.moved : null),
    { smoothing: SMOOTHING },
  );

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
