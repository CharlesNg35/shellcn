import { onScopeDispose, ref, watch, type Ref } from "vue";
import {
  isFinalCloseCode,
  isFinalHttpFailure,
} from "@/composables/streamFailure";

const DELAYS_MS = [1000, 2000, 4000, 8000, 15000, 30000];
const MAX_ATTEMPTS = 8;
const NORMAL_CLOSE = 1000;

// A followed log stream ends when its source restarts or the path drops.
// Resume it with backoff, but only while that can bring new lines:
// - a stream that ends normally without a single new line since it (re)opened
//   is final, since its source has stopped (an exited container, a completed
//   pod) and resuming would only replay the end of its log;
// - a failure the server marks as client-side (invalid input, forbidden, not
//   found) would repeat, so it is not retried;
// - drops are retried a bounded number of times, reset once lines flow again.
export function useLogResume(opts: {
  status: Ref<string>;
  closeCode: Ref<number | undefined>;
  failureStatus?: Ref<number | undefined>;
  enabled: () => boolean;
  resume: () => Promise<void>;
}) {
  const waiting = ref(false);
  const exhausted = ref(false);
  const ended = ref(false);
  let attempts = 0;
  let quietSinceOpen = true;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function cancel(): void {
    if (timer) clearTimeout(timer);
    timer = undefined;
    waiting.value = false;
  }

  function isFinal(): boolean {
    if (opts.status.value === "error") {
      return isFinalHttpFailure(opts.failureStatus?.value);
    }
    const code = opts.closeCode.value;
    return isFinalCloseCode(code) || (code === NORMAL_CLOSE && quietSinceOpen);
  }

  function schedule(): void {
    if (timer || !opts.enabled()) return;
    if (isFinal()) {
      ended.value = true;
      return;
    }
    if (attempts >= MAX_ATTEMPTS) {
      exhausted.value = true;
      return;
    }
    const delay = DELAYS_MS[Math.min(attempts, DELAYS_MS.length - 1)];
    attempts += 1;
    waiting.value = true;
    timer = setTimeout(() => {
      timer = undefined;
      waiting.value = false;
      quietSinceOpen = true;
      void opts.resume();
    }, delay);
  }

  // Call for every line the stream adds that the viewer did not have yet.
  function progressed(): void {
    attempts = 0;
    quietSinceOpen = false;
    exhausted.value = false;
    ended.value = false;
  }

  function reset(): void {
    cancel();
    attempts = 0;
    quietSinceOpen = true;
    exhausted.value = false;
    ended.value = false;
  }

  watch(opts.status, (next, prev) => {
    if ((next === "closed" || next === "error") && prev !== next) schedule();
  });

  onScopeDispose(cancel);

  return { waiting, exhausted, ended, progressed, reset, cancel };
}
