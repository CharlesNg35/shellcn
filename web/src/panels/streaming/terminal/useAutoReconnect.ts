import { computed, onScopeDispose, ref, watch, type Ref } from "vue";
import { useDocumentVisibility, useOnline } from "@vueuse/core";
import type { ChannelStatus } from "@/stores/streamChannels";

export const RECONNECT_BASE_MS = 1000;
export const RECONNECT_MAX_MS = 30_000;
export const RECONNECT_MAX_ATTEMPTS = 8;

// Close codes that mean "the path dropped", not "the session ended": abnormal
// closure (network loss), going away and service restart. A normal close (the
// user typed exit) or a server error with a reason needs a human decision.
const RETRYABLE_CLOSE_CODES = new Set([1001, 1006, 1012, 1013]);

export type ReconnectPhase = "idle" | "waiting" | "reconnecting" | "exhausted";

export function reconnectDelay(attempt: number, random = Math.random): number {
  const base = Math.min(RECONNECT_MAX_MS, RECONNECT_BASE_MS * 2 ** attempt);
  return Math.round(base * (0.8 + random() * 0.4));
}

// A refused ticket (401, 403, 404, 422…) fails the same way on every retry; only
// timeouts, rate limits, server errors and network failures may clear up.
function isFinalHttpFailure(http: number | undefined): boolean {
  return (
    http !== undefined &&
    http >= 400 &&
    http < 500 &&
    http !== 408 &&
    http !== 429
  );
}

export function isRetryableDrop(
  status: ChannelStatus,
  closeCode: number | undefined,
  failureStatus?: number,
): boolean {
  if (status === "error") return !isFinalHttpFailure(failureStatus);
  return (
    status === "closed" &&
    closeCode !== undefined &&
    RETRYABLE_CLOSE_CODES.has(closeCode)
  );
}

export interface AutoReconnectOptions {
  status: Ref<ChannelStatus>;
  closeCode: Ref<number | undefined>;
  reconnect: () => Promise<void>;
  enabled?: Ref<boolean>;
  // HTTP status of the last failed ticket request, if that is why it failed.
  failureStatus?: Ref<number | undefined>;
  // True while the user's own reconnect runs; its transient states are not drops.
  busy?: Ref<boolean>;
}

// Reconnects a dropped stream with exponential backoff and jitter. It waits
// while the browser is offline or the page is hidden, and retries at once when
// either comes back, so a laptop waking up recovers without a click.
export function useAutoReconnect(options: AutoReconnectOptions) {
  const online = useOnline();
  const visibility = useDocumentVisibility();
  const phase = ref<ReconnectPhase>("idle");
  const attempt = ref(0);
  const retryAt = ref<number | null>(null);
  const now = ref(Date.now());
  let everOpen = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let ticker: ReturnType<typeof setInterval> | undefined;

  const secondsLeft = computed(() =>
    retryAt.value === null
      ? 0
      : Math.max(0, Math.ceil((retryAt.value - now.value) / 1000)),
  );

  function clearTimers(): void {
    clearTimeout(timer);
    clearInterval(ticker);
    timer = undefined;
    ticker = undefined;
    retryAt.value = null;
  }

  function cancel(): void {
    clearTimers();
    phase.value = "idle";
  }

  async function attemptNow(): Promise<void> {
    clearTimers();
    phase.value = "reconnecting";
    attempt.value += 1;
    try {
      await options.reconnect();
    } catch {
      /* treated like any failed attempt below */
    }
    if (phase.value === "reconnecting" && isSettledFailure()) retryOrStop();
  }

  function retryOrStop(): void {
    if (isFinalHttpFailure(options.failureStatus?.value)) cancel();
    else schedule();
  }

  function isSettledFailure(): boolean {
    const status = options.status.value;
    return status === "closed" || status === "error";
  }

  function canRunNow(): boolean {
    return online.value && visibility.value !== "hidden";
  }

  function schedule(): void {
    if (options.enabled && !options.enabled.value) return;
    if (attempt.value >= RECONNECT_MAX_ATTEMPTS) {
      clearTimers();
      phase.value = "exhausted";
      return;
    }
    clearTimers();
    phase.value = "waiting";
    if (!canRunNow()) return;
    const delay = reconnectDelay(attempt.value);
    retryAt.value = Date.now() + delay;
    now.value = Date.now();
    ticker = setInterval(() => (now.value = Date.now()), 1000);
    timer = setTimeout(() => void attemptNow(), delay);
  }

  watch(options.status, (status) => {
    if (status === "open") {
      everOpen = true;
      attempt.value = 0;
      cancel();
      return;
    }
    if (status === "connecting" || options.busy?.value) return;
    // Once retrying, any failure backs off again: the server may still be
    // restarting and answer with an error close before it is back.
    if (phase.value === "reconnecting") {
      retryOrStop();
      return;
    }
    if (
      everOpen &&
      phase.value === "idle" &&
      isRetryableDrop(
        status,
        options.closeCode.value,
        options.failureStatus?.value,
      )
    ) {
      schedule();
    }
  });

  watch([online, visibility], () => {
    if (phase.value !== "waiting") return;
    if (canRunNow()) void attemptNow();
    else clearTimers();
  });

  onScopeDispose(clearTimers);

  return {
    phase,
    attempt,
    secondsLeft,
    online,
    retryNow: attemptNow,
    cancel,
  };
}
