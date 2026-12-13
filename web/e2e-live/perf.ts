import { test, type Page } from "@playwright/test";
import { measureHeap } from "./heap";

// perfSpec makes the calling spec file run untraced. Playwright's trace
// recorder snapshots the DOM in the page's main thread on every action, which
// on a long grid or log is a 50–90 ms long task the spec would measure as the
// app's own. `trace` can only be set through test.use (test.extend cannot
// override it), so a perf spec calls this once at its top level.
export function perfSpec(): void {
  test.use({ trace: "off" });
}

export interface PerfReport {
  longTasks: number;
  blockingMs: number;
  longestMs: number;
  fpsAvg: number;
  fpsMin: number;
  heapUsedBytes: number;
}

interface Sampler {
  longTasks: number;
  blockingMs: number;
  longestMs: number;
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
    const s: Sampler = {
      longTasks: 0,
      blockingMs: 0,
      longestMs: 0,
      frames: [],
      stop() {},
    };
    const observer = new PerformanceObserver((list) => {
      for (const e of list.getEntries()) {
        s.longTasks += 1;
        s.blockingMs += Math.max(0, e.duration - 50);
        s.longestMs = Math.max(s.longestMs, e.duration);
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
        longestMs: s.longestMs,
        frames: s.frames,
      };
    });
    const heap = await measureHeap(page);
    const fps = sample.frames.length ? sample.frames : [0];
    return {
      longTasks: sample.longTasks,
      blockingMs: Math.round(sample.blockingMs),
      longestMs: Math.round(sample.longestMs),
      fpsAvg: Math.round(fps.reduce((a, b) => a + b, 0) / fps.length),
      fpsMin: Math.round(Math.min(...fps)),
      heapUsedBytes: heap.usedBytes,
    };
  };
}

// Samples the page's CPU while an interaction runs; stop() returns the hottest
// functions by self time, to find what a slow interaction spends itself on.
// Function names are only readable on an unminified build.
export async function startProfile(
  page: Page,
  top = 25,
): Promise<() => Promise<string[]>> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Profiler.enable");
  await cdp.send("Profiler.setSamplingInterval", { interval: 200 });
  await cdp.send("Profiler.start");
  return async () => {
    const { profile } = await cdp.send("Profiler.stop");
    await cdp.detach();
    const self = new Map<string, number>();
    const dt = profile.timeDeltas ?? [];
    const byId = new Map(profile.nodes.map((n) => [n.id, n]));
    (profile.samples ?? []).forEach((id, i) => {
      const f = byId.get(id)?.callFrame;
      if (!f) return;
      const key = `${f.functionName || "(anon)"} ${f.url.split("/").pop()}:${f.lineNumber}`;
      self.set(key, (self.get(key) ?? 0) + (dt[i] ?? 0) / 1000);
    });
    return [...self.entries()]
      .sort((a, b) => b[1] - a[1])
      .slice(0, top)
      .map(([k, ms]) => `${Math.round(ms)}ms ${k}`);
  };
}
