import { computed, onScopeDispose, ref, watch, type Ref } from "vue";
import {
  isFinalCloseCode,
  isFinalHttpFailure,
} from "@/composables/streamFailure";

export type ResumePhase =
  | "live"
  // The path dropped; reconnecting with backoff.
  | "retrying"
  // The source stopped; polling in case it restarts.
  | "restarting"
  // The source stopped and did not come back, or cannot be resumed safely.
  | "ended"
  // Reconnecting gave up after repeated drops.
  | "exhausted"
  // The server refused the stream; retrying would fail the same way.
  | "refused";

const DROP_DELAYS_MS = [1000, 2000, 4000, 8000, 15000, 30000];
export const MAX_DROPS = 8;
// About five minutes in all, past the kubelet's longest crash-loop back-off.
const RESTART_DELAYS_MS = [
  2000, 5000, 10000, 20000, 30000, 60000, 60000, 60000, 60000,
];
const NORMAL_CLOSE = 1000;

// A followed log stream ends when its source stops or the path drops; resume
// it only while that can bring new lines, and never in a loop:
// - a drop is retried with backoff, at most MAX_DROPS times;
// - a stream that ends normally without a single new line since it opened
//   means the source stopped (an exited container, a crash-looping pod), so
//   it is polled on a slow schedule to follow a restart, then given up;
// - a failure the server marks as client-side would repeat, and a source the
//   viewer cannot resume without replaying lines (`canResume`) is not
//   resumed at all.
// Only lines the viewer did not have yet (`progressed`) reset the budgets.
export function useLogResume(opts: {
  status: Ref<string>;
  closeCode: Ref<number | undefined>;
  failureStatus?: Ref<number | undefined>;
  enabled: () => boolean;
  canResume: () => boolean;
  resume: () => Promise<void>;
}) {
  const phase = ref<ResumePhase>("live");
  const waiting = ref(false);
  let drops = 0;
  let restarts = 0;
  let quietSinceOpen = true;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function cancel(): void {
    if (timer) clearTimeout(timer);
    timer = undefined;
    waiting.value = false;
  }

  function refused(): boolean {
    if (opts.status.value === "error") {
      return isFinalHttpFailure(opts.failureStatus?.value);
    }
    return isFinalCloseCode(opts.closeCode.value);
  }

  function wait(delay: number): void {
    waiting.value = true;
    timer = setTimeout(() => {
      timer = undefined;
      waiting.value = false;
      quietSinceOpen = true;
      void opts.resume();
    }, delay);
  }

  function schedule(): void {
    if (timer || !opts.enabled()) return;
    if (refused()) {
      phase.value = "refused";
      return;
    }
    const normal =
      opts.status.value !== "error" && opts.closeCode.value === NORMAL_CLOSE;
    if (!opts.canResume()) {
      // A drop keeps the plain disconnected state; either way the user
      // reconnects, which reloads the log.
      if (normal) phase.value = "ended";
      return;
    }
    const stopped = normal && quietSinceOpen;
    if (stopped) {
      if (restarts >= RESTART_DELAYS_MS.length) {
        phase.value = "ended";
        return;
      }
      phase.value = "restarting";
      wait(RESTART_DELAYS_MS[restarts++]);
      return;
    }
    if (drops >= MAX_DROPS) {
      phase.value = "exhausted";
      return;
    }
    phase.value = "retrying";
    wait(DROP_DELAYS_MS[Math.min(drops++, DROP_DELAYS_MS.length - 1)]);
  }

  // Call for every line the stream adds that the viewer did not have yet.
  function progressed(): void {
    drops = 0;
    restarts = 0;
    quietSinceOpen = false;
    phase.value = "live";
  }

  function reset(): void {
    cancel();
    drops = 0;
    restarts = 0;
    quietSinceOpen = true;
    phase.value = "live";
  }

  watch(opts.status, (next, prev) => {
    if ((next === "closed" || next === "error") && prev !== next) schedule();
  });

  onScopeDispose(cancel);

  return {
    phase,
    waiting,
    ended: computed(() => phase.value === "ended"),
    exhausted: computed(() => phase.value === "exhausted"),
    progressed,
    reset,
    cancel,
  };
}
