import { layoutGraph, type LayoutEdge, type LayoutNode } from "./layout";
import type { GraphLayoutMode, Point } from "./types";

// Layered layout grows super-linearly: about 30 ms at 40 nodes, 400 ms at 150
// and seconds past 300. Below this it finishes within a couple of frames and
// stays on the main thread so nodes and positions arrive together.
export const WORKER_THRESHOLD = 40;

export interface LayoutJob {
  nodes: LayoutNode[];
  edges: LayoutEdge[];
  mode: GraphLayoutMode;
  aspect: number;
}

export type LayoutResult = Map<string, Point>;

interface WorkerLike {
  onmessage: ((event: MessageEvent<[string, Point][]>) => void) | null;
  onerror: ((event: ErrorEvent) => void) | null;
  postMessage(job: LayoutJob): void;
  terminate(): void;
}

function spawnWorker(): WorkerLike | null {
  if (typeof Worker === "undefined") return null;
  return new Worker(new URL("./layout.worker.ts", import.meta.url), {
    type: "module",
  }) as unknown as WorkerLike;
}

function runInline(job: LayoutJob): LayoutResult {
  return layoutGraph(job.nodes, job.edges, job.mode, job.aspect);
}

// Large layouts run off the main thread. A newer job supersedes the running
// one: the worker is terminated and the stale promise resolves to null.
export function createLayoutRunner(
  spawn: () => WorkerLike | null = spawnWorker,
) {
  let worker: WorkerLike | null = null;
  let settle: ((result: LayoutResult | null) => void) | null = null;

  function cancel(): void {
    if (!settle) return;
    worker?.terminate();
    worker = null;
    const done = settle;
    settle = null;
    done(null);
  }

  function run(job: LayoutJob): LayoutResult | Promise<LayoutResult | null> {
    cancel();
    if (job.nodes.length <= WORKER_THRESHOLD) return runInline(job);
    worker ??= spawn();
    const active = worker;
    if (!active) return runInline(job);
    return new Promise((resolve) => {
      settle = resolve;
      active.onmessage = (event) => {
        if (settle !== resolve) return;
        settle = null;
        resolve(new Map(event.data));
      };
      active.onerror = (event) => {
        event.preventDefault();
        if (settle !== resolve) return;
        settle = null;
        active.terminate();
        if (worker === active) worker = null;
        resolve(runInline(job));
      };
      active.postMessage(job);
    });
  }

  function dispose(): void {
    cancel();
    worker?.terminate();
    worker = null;
  }

  return { run, cancel, dispose };
}
