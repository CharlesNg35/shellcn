import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { live } from "./env";
import { expect, grid, main, openTreeItem } from "./smoke";
import { screenshotQuietly } from "./snap";

export const screensDir = resolve(live.root, "tmp/screens/observability");
mkdirSync(screensDir, { recursive: true });

export async function shot(
  target: Page | Locator,
  name: string,
): Promise<void> {
  await screenshotQuietly(target, {
    path: resolve(screensDir, `${name}.png`),
  });
}

export async function openContainerTab(
  page: Page,
  container: string,
  tab: string,
): Promise<void> {
  await openTreeItem(page, "Containers");
  const row = grid(page)
    .getByRole("row")
    .filter({ hasText: container })
    .first();
  await expect(row).toBeVisible({ timeout: 20_000 });
  await row.click();
  await main(page).getByRole("tab", { name: tab, exact: true }).click();
}

export function logViewport(page: Page): Locator {
  return main(page).locator('[data-test="log-viewport"]:visible').first();
}

// Passes once the newest line keeps changing, i.e. the stream is flowing again.
export async function expectLinesFlowing(
  page: Page,
  timeout = 60_000,
): Promise<void> {
  const newest = logViewport(page).locator('[data-test="log-text"]').last();
  await expect
    .poll(
      async () => {
        const a = await newest.textContent().catch(() => null);
        await page.waitForTimeout(2000);
        const b = await newest.textContent().catch(() => null);
        return a !== null && b !== null && a !== b;
      },
      { timeout, intervals: [500] },
    )
    .toBe(true);
}

export function logCount(page: Page): Locator {
  return main(page).locator('[data-test="log-count"]:visible').first();
}

export interface FrameStats {
  fps: number;
  longTasks: number;
  longTaskMs: number;
  worstFrameMs: number;
}

// A streaming view stays usable when no frame freezes long enough to feel
// stuck and the main thread is mostly free. Raw fps depends on the runner's
// CPU and GPU (a shared CI runner reads 22-30 fps for a smooth view), so it is
// logged but not gated.
export const SMOOTH_WORST_FRAME_MS = 250;
export const SMOOTH_MAX_BUSY_SHARE = 0.5;

export function smoothness(frames: FrameStats, windowMs: number) {
  return {
    ...frames,
    busyShare: Math.round((frames.longTaskMs / windowMs) * 100) / 100,
  };
}

// Samples requestAnimationFrame cadence and long tasks in the page for `ms`.
export async function measureFrames(
  page: Page,
  ms: number,
): Promise<FrameStats> {
  return page.evaluate(async (duration) => {
    let longTasks = 0;
    let longTaskMs = 0;
    const observer = new PerformanceObserver((list) => {
      for (const entry of list.getEntries()) {
        longTasks += 1;
        longTaskMs += entry.duration;
      }
    });
    observer.observe({ type: "longtask", buffered: false });
    let frames = 0;
    let worst = 0;
    let last = performance.now();
    const start = last;
    await new Promise<void>((done) => {
      const tick = (now: number) => {
        frames += 1;
        worst = Math.max(worst, now - last);
        last = now;
        if (now - start < duration) requestAnimationFrame(tick);
        else done();
      };
      requestAnimationFrame(tick);
    });
    observer.disconnect();
    const elapsed = performance.now() - start;
    return {
      fps: Math.round((frames / elapsed) * 1000 * 10) / 10,
      longTasks,
      longTaskMs: Math.round(longTaskMs),
      worstFrameMs: Math.round(worst),
    };
  }, ms);
}
