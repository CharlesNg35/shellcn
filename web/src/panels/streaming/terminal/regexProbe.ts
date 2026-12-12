import type { RegexScan } from "./regexScan";

export const RegexVerdict = {
  Ok: "ok",
  Slow: "slow",
  Cancelled: "cancelled",
} as const;
export type RegexVerdict = (typeof RegexVerdict)[keyof typeof RegexVerdict];

// The addon makes several passes per search on the main thread, so its cost is
// a multiple of the single scan timed here.
export const REGEX_PROBE_BUDGET_MS = 120;

export interface ProbeWorker {
  onmessage: ((event: MessageEvent) => void) | null;
  onerror: ((event: ErrorEvent) => void) | null;
  postMessage(message: unknown): void;
  terminate(): void;
}

function spawnWorker(): ProbeWorker | null {
  if (typeof Worker === "undefined") return null;
  return new Worker(new URL("./regexProbe.worker.ts", import.meta.url), {
    type: "module",
  });
}

// The search addon runs patterns synchronously on the main thread, where a
// catastrophic one (`(a+)+$` against a line of `=`) freezes the tab for good.
// The same scan runs first in a worker that is killed once it overruns the
// budget, so only patterns that finish in time ever reach the addon. Aborting
// kills the scan at once.
export function probeRegex(
  scan: RegexScan,
  budgetMs = REGEX_PROBE_BUDGET_MS,
  spawn: () => ProbeWorker | null = spawnWorker,
  signal?: AbortSignal,
): Promise<RegexVerdict> {
  if (signal?.aborted) return Promise.resolve(RegexVerdict.Cancelled);
  const worker = spawn();
  if (!worker) return Promise.resolve(RegexVerdict.Ok);
  return new Promise((resolve) => {
    const cancel = () => finish(RegexVerdict.Cancelled);
    const finish = (verdict: RegexVerdict) => {
      clearTimeout(timer);
      signal?.removeEventListener("abort", cancel);
      worker.onmessage = null;
      worker.onerror = null;
      worker.terminate();
      resolve(verdict);
    };
    const timer = setTimeout(() => finish(RegexVerdict.Slow), budgetMs);
    signal?.addEventListener("abort", cancel);
    worker.onmessage = () => finish(RegexVerdict.Ok);
    // A worker that cannot load must not take search away with it.
    worker.onerror = () => finish(RegexVerdict.Ok);
    worker.postMessage(scan);
  });
}
