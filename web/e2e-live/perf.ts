import type { Page } from "@playwright/test";
import { measureHeap } from "./heap";

export interface PerfReport {
  longTasks: number;
  blockingMs: number;
  fpsAvg: number;
  fpsMin: number;
  heapUsedBytes: number;
}

interface Sampler {
  longTasks: number;
  blockingMs: number;
  frames: number[];
  stop: () => void;
}

declare global {
  interface Window {
    __livePerf?: Sampler;
  }
}

// Starts sampling long tasks and per-second frame rate in the page; the
// returned stop() ends sampling and adds a post-GC heap reading.
export async function startPerf(
  page: Page,
): Promise<() => Promise<PerfReport>> {
  await page.evaluate(() => {
    const s: Sampler = { longTasks: 0, blockingMs: 0, frames: [], stop() {} };
    const observer = new PerformanceObserver((list) => {
      for (const e of list.getEntries()) {
        s.longTasks += 1;
        s.blockingMs += Math.max(0, e.duration - 50);
      }
    });
    observer.observe({ type: "longtask", buffered: false });
    let count = 0;
    let since = performance.now();
    let running = true;
    const tick = (now: number) => {
      if (!running) return;
      count += 1;
      if (now - since >= 1000) {
        s.frames.push((count * 1000) / (now - since));
        count = 0;
        since = now;
      }
      requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
    s.stop = () => {
      running = false;
      observer.disconnect();
    };
    window.__livePerf = s;
  });
  return async () => {
    const sample = await page.evaluate(() => {
      const s = window.__livePerf;
      if (!s) throw new Error("perf sampling was not started");
      s.stop();
      delete window.__livePerf;
      return {
        longTasks: s.longTasks,
        blockingMs: s.blockingMs,
        frames: s.frames,
      };
    });
    const heap = await measureHeap(page);
    const fps = sample.frames.length ? sample.frames : [0];
    return {
      longTasks: sample.longTasks,
      blockingMs: Math.round(sample.blockingMs),
      fpsAvg: Math.round(fps.reduce((a, b) => a + b, 0) / fps.length),
      fpsMin: Math.round(Math.min(...fps)),
      heapUsedBytes: heap.usedBytes,
    };
  };
}
