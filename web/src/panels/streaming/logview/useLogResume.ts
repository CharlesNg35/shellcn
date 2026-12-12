import { onScopeDispose, ref, watch, type Ref } from "vue";

const DELAYS_MS = [1000, 2000, 4000, 8000, 15000, 30000];
const MAX_ATTEMPTS = 8;

// A followed log stream ends whenever its source restarts (a container exits,
// a pod is replaced). Resume it with backoff instead of leaving a dead view;
// attempts reset only once lines flow again, so a source that stays down is
// not retried forever.
export function useLogResume(opts: {
  status: Ref<string>;
  enabled: () => boolean;
  resume: () => Promise<void>;
}) {
  const waiting = ref(false);
  const exhausted = ref(false);
  let attempts = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function cancel(): void {
    if (timer) clearTimeout(timer);
    timer = undefined;
    waiting.value = false;
  }

  function schedule(): void {
    if (timer || !opts.enabled()) return;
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
      void opts.resume();
    }, delay);
  }

  function progressed(): void {
    attempts = 0;
    exhausted.value = false;
  }

  function reset(): void {
    cancel();
    progressed();
  }

  watch(opts.status, (next, prev) => {
    if ((next === "closed" || next === "error") && prev !== next) schedule();
  });

  onScopeDispose(cancel);

  return { waiting, exhausted, progressed, reset, cancel };
}
