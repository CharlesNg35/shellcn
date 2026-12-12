import { onScopeDispose, ref, shallowRef } from "vue";
import type { HTTPResponse } from "./httpRequestModel";

export const DEFAULT_TIMEOUT_MS = 60_000;

export type HTTPRunner = (signal: AbortSignal) => Promise<HTTPResponse>;

export interface HTTPExecution {
  response: HTTPResponse;
  elapsedMs: number;
}

export class RequestTimeoutError extends Error {
  constructor(ms: number) {
    super(`Request timed out after ${Math.round(ms / 1000)} s.`);
    this.name = "RequestTimeoutError";
  }
}

class RequestCancelledError extends Error {
  constructor() {
    super("Request cancelled.");
    this.name = "AbortError";
  }
}

function abortion(ctrl: AbortController): Promise<never> {
  const pending = new Promise<never>((_, reject) => {
    ctrl.signal.addEventListener("abort", () => reject(ctrl.signal.reason), {
      once: true,
    });
  });
  pending.catch(() => {});
  return pending;
}

export type SendOutcome = "ok" | "error" | "cancelled" | "stale";

// Only the latest request may land: a newer send or a cancel aborts the
// previous one, and its late result is discarded by the generation check.
export function useHttpExecutor(timeoutMs = DEFAULT_TIMEOUT_MS) {
  const result = shallowRef<HTTPExecution | null>(null);
  const loading = ref(false);
  const error = ref<string | null>(null);
  const cancelled = ref(false);
  let generation = 0;
  let controller: AbortController | null = null;

  function abortCurrent(reason: Error): void {
    controller?.abort(reason);
    controller = null;
  }

  async function send(run: HTTPRunner): Promise<SendOutcome> {
    abortCurrent(new RequestCancelledError());
    const gen = ++generation;
    const ctrl = new AbortController();
    controller = ctrl;
    const timer = setTimeout(
      () => ctrl.abort(new RequestTimeoutError(timeoutMs)),
      timeoutMs,
    );
    loading.value = true;
    error.value = null;
    cancelled.value = false;
    const started = performance.now();
    try {
      const response = await Promise.race([run(ctrl.signal), abortion(ctrl)]);
      if (gen !== generation) return "stale";
      result.value = {
        response: response ?? {},
        elapsedMs: performance.now() - started,
      };
      return "ok";
    } catch (e) {
      if (gen !== generation) return "stale";
      if (e instanceof RequestCancelledError) {
        cancelled.value = true;
        return "cancelled";
      }
      error.value = (e as Error)?.message || "Request failed.";
      return "error";
    } finally {
      clearTimeout(timer);
      if (gen === generation) {
        loading.value = false;
        if (controller === ctrl) controller = null;
      }
    }
  }

  function cancel(): void {
    if (!loading.value) return;
    abortCurrent(new RequestCancelledError());
    generation += 1;
    loading.value = false;
    cancelled.value = true;
  }

  onScopeDispose(() => abortCurrent(new RequestCancelledError()));

  return { result, loading, error, cancelled, send, cancel };
}
