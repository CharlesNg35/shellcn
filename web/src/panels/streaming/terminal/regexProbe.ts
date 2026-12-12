import type { RegexScan } from "./regexScan";

export const RegexVerdict = {
  Ok: "ok",
  Slow: "slow",
} as const;
export type RegexVerdict = (typeof RegexVerdict)[keyof typeof RegexVerdict];

export const REGEX_PROBE_BUDGET_MS = 500;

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
// budget, so only patterns that finish in time ever reach the addon.
export function probeRegex(
  scan: RegexScan,
  budgetMs = REGEX_PROBE_BUDGET_MS,
  spawn: () => ProbeWorker | null = spawnWorker,
): Promise<RegexVerdict> {
  const worker = spawn();
  if (!worker) return Promise.resolve(RegexVerdict.Ok);
  return new Promise((resolve) => {
    const finish = (verdict: RegexVerdict) => {
      clearTimeout(timer);
      worker.onmessage = null;
      worker.onerror = null;
      worker.terminate();
      resolve(verdict);
    };
    const timer = setTimeout(() => finish(RegexVerdict.Slow), budgetMs);
    worker.onmessage = () => finish(RegexVerdict.Ok);
    // A worker that cannot load must not take search away with it.
    worker.onerror = () => finish(RegexVerdict.Ok);
    worker.postMessage(scan);
  });
}
