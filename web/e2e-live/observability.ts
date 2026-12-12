import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { live } from "./env";
import { expect, grid, main, openTreeItem } from "./smoke";

export const screensDir = resolve(live.root, "tmp/screens/observability");
mkdirSync(screensDir, { recursive: true });

export async function shot(
  target: Page | Locator,
  name: string,
): Promise<void> {
  await target.screenshot({ path: resolve(screensDir, `${name}.png`) });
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

export function logCount(page: Page): Locator {
  return main(page).locator('[data-test="log-count"]:visible').first();
}

export interface FrameStats {
  fps: number;
  longTasks: number;
  longTaskMs: number;
  worstFrameMs: number;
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
