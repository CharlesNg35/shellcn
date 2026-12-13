import { ref, watch, type Ref } from "vue";
import { useIntervalFn } from "@vueuse/core";

export interface ByteRateOptions {
  // Weight of the newest sample; 1 reports each second's rate as it is.
  smoothing?: number;
  // Samples only while true; the rate drops to 0 when it turns false.
  active?: Ref<boolean>;
  intervalMs?: number;
}

// Bytes per second from a growing byte count, sampled once a second. A null
// count means nothing is moving: the rate goes to 0 and the next count starts
// a fresh measurement.
export function useByteRate(
  read: () => number | null,
  options: ByteRateOptions = {},
) {
  const smoothing = options.smoothing ?? 1;
  const rate = ref(0);
  // Counts samples, for readouts that show other values taken alongside.
  const samples = ref(0);
  // False until two counts have been taken since the last reset.
  const measured = ref(false);
  let last: { at: number; bytes: number } | null = null;

  function reset(): void {
    rate.value = 0;
    measured.value = false;
    last = null;
  }

  function sample(now = performance.now()): void {
    samples.value++;
    const bytes = read();
    if (bytes === null) {
      reset();
      return;
    }
    if (last && now > last.at) {
      const current =
        (Math.max(0, bytes - last.bytes) * 1000) / (now - last.at);
      rate.value =
        rate.value && smoothing < 1
          ? rate.value * (1 - smoothing) + current * smoothing
          : current;
      measured.value = true;
    }
    last = { at: now, bytes };
  }

  const { pause, resume } = useIntervalFn(
    () => sample(),
    options.intervalMs ?? 1000,
    { immediate: !options.active },
  );
  if (options.active) {
    watch(
      options.active,
      (on) => {
        reset();
        if (on) {
          sample();
          resume();
        } else {
          pause();
        }
      },
      { immediate: true },
    );
  }

  return { rate, measured, samples, sample, reset };
}
