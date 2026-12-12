import { describe, expect, it, vi } from "vitest";
import {
  WORKER_THRESHOLD,
  createLayoutRunner,
  type LayoutJob,
} from "./layoutRunner";
import type { Point } from "./types";

function job(count: number): LayoutJob {
  return {
    nodes: Array.from({ length: count }, (_, i) => ({
      id: `n${i}`,
      size: { width: 100, height: 40 },
    })),
    edges: [],
    mode: "grid",
    aspect: 1.6,
  };
}

function fakeWorker() {
  const worker = {
    onmessage: null as ((e: MessageEvent<[string, Point][]>) => void) | null,
    onerror: null as ((e: ErrorEvent) => void) | null,
    posted: [] as LayoutJob[],
    postMessage(j: LayoutJob) {
      worker.posted.push(j);
    },
    terminate: vi.fn(),
    reply(entries: [string, Point][]) {
      worker.onmessage?.({ data: entries } as MessageEvent<[string, Point][]>);
    },
    fail() {
      worker.onerror?.({ preventDefault: () => {} } as ErrorEvent);
    },
  };
  return worker;
}

describe("createLayoutRunner", () => {
  it("lays out small graphs inline without spawning a worker", () => {
    const spawn = vi.fn();
    const runner = createLayoutRunner(spawn);
    const result = runner.run(job(WORKER_THRESHOLD));
    expect(result).toBeInstanceOf(Map);
    expect((result as Map<string, Point>).size).toBe(WORKER_THRESHOLD);
    expect(spawn).not.toHaveBeenCalled();
  });

  it("lays out large graphs in a worker", async () => {
    const worker = fakeWorker();
    const runner = createLayoutRunner(() => worker);
    const pending = runner.run(job(WORKER_THRESHOLD + 1));
    expect(pending).toBeInstanceOf(Promise);
    expect(worker.posted).toHaveLength(1);
    worker.reply([["n0", { x: 5, y: 6 }]]);
    expect(await pending).toEqual(new Map([["n0", { x: 5, y: 6 }]]));
  });

  it("drops a superseded job and terminates its worker", async () => {
    const first = fakeWorker();
    const second = fakeWorker();
    const queue = [first, second];
    const runner = createLayoutRunner(() => queue.shift()!);
    const stale = runner.run(job(WORKER_THRESHOLD + 1));
    const fresh = runner.run(job(WORKER_THRESHOLD + 2));
    expect(await stale).toBeNull();
    expect(first.terminate).toHaveBeenCalled();
    expect(second.posted).toHaveLength(1);
    second.reply([["n1", { x: 1, y: 2 }]]);
    expect(await fresh).toEqual(new Map([["n1", { x: 1, y: 2 }]]));
  });

  it("falls back to the main thread when the worker fails", async () => {
    const worker = fakeWorker();
    const runner = createLayoutRunner(() => worker);
    const pending = runner.run(job(WORKER_THRESHOLD + 1));
    worker.fail();
    const result = await pending;
    expect(result?.size).toBe(WORKER_THRESHOLD + 1);
    expect(worker.terminate).toHaveBeenCalled();
  });

  it("runs inline when workers are unavailable", () => {
    const runner = createLayoutRunner(() => null);
    expect(runner.run(job(WORKER_THRESHOLD + 1))).toBeInstanceOf(Map);
  });

  it("resolves a pending job to null on dispose", async () => {
    const worker = fakeWorker();
    const runner = createLayoutRunner(() => worker);
    const pending = runner.run(job(WORKER_THRESHOLD + 1));
    runner.dispose();
    expect(await pending).toBeNull();
    expect(worker.terminate).toHaveBeenCalled();
  });
});
