import type { Page } from "@playwright/test";
import { startPerf, type PerfReport } from "./perf";
import { expandTree, expect, main, openTreeItem, test } from "./smoke";

export const LONGEST_TASK_MS = 50;

export const RUNS = 10;

export const strict = process.env.LIVE_PERF_STRICT !== "0";

export function report(name: string, value: unknown): void {
  test
    .info()
    .annotations.push({ type: name, description: JSON.stringify(value) });
  console.log(`[perf] ${name}: ${JSON.stringify(value)}`);
}

// Scrolls the tallest scrollable element under main, a step per frame pair,
// so the same measure works whatever renders the grid.

export async function scrollResults(page: Page): Promise<void> {
  await page.evaluate(async () => {
    const candidates = [
      ...document.querySelectorAll<HTMLElement>("main *"),
    ].filter((el) => {
      const o = getComputedStyle(el).overflowY;
      return (
        (o === "auto" || o === "scroll") &&
        el.scrollHeight > el.clientHeight + 50
      );
    });
    const el = candidates.sort((a, b) => b.scrollHeight - a.scrollHeight)[0];
    if (!el) throw new Error("no scrollable result");
    const max = el.scrollHeight - el.clientHeight;
    for (let i = 1; i <= 60; i++) {
      el.scrollTop = (max * i) / 60;
      await new Promise((r) =>
        requestAnimationFrame(() => requestAnimationFrame(r)),
      );
    }
  });
}

export function editor(page: Page) {
  return main(page).getByRole("textbox", { name: "SQL editor" });
}

export async function runQuery(page: Page, sql: string): Promise<void> {
  await editor(page).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(sql);
  await page.keyboard.press("Escape");
}

export async function measureRuns(
  page: Page,
  name: string,
): Promise<{ medianLongestMs: number }> {
  const run = main(page).getByRole("button", {
    name: "Run query",
    exact: true,
  });
  const reports: PerfReport[] = [];
  for (let i = 0; i < RUNS; i++) {
    await expect(run).toBeEnabled({ timeout: 30_000 });
    const stop = await startPerf(page);
    await run.click();
    await expect(run).toBeEnabled({ timeout: 30_000 });
    await expect(main(page).getByText("500 rows").first()).toBeVisible({
      timeout: 30_000,
    });
    await page.waitForTimeout(500);
    reports.push(await stop());
  }
  const longest = reports.map((r) => r.longestMs).sort((a, b) => a - b);
  const summary = {
    medianLongestMs: longest[Math.floor(RUNS / 2)]!,
    worstLongestMs: longest.at(-1)!,
    longTasks: reports.reduce((n, r) => n + r.longTasks, 0),
    blockingMs: reports.reduce((n, r) => n + r.blockingMs, 0),
  };
  report(`${name}-runs`, summary);
  return summary;
}

export async function sqlConsole(
  page: Page,
  connectLive: (name: "postgresql" | "mysql") => Promise<unknown>,
  name: "postgresql" | "mysql",
): Promise<void> {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive(name);
  await expandTree(
    page,
    name === "postgresql"
      ? ["Databases", "shop", "public"]
      : ["Databases", "shop"],
  );
  await openTreeItem(page, "customers");
  await main(page).getByRole("tab", { name: "SQL", exact: true }).click();
  await expect(editor(page)).toBeVisible();
  await runQuery(page, "SELECT * FROM customers LIMIT 500");
  const runs = await measureRuns(page, `${name}-500`);
  const stop = await startPerf(page);
  await scrollResults(page);
  const scroll = await stop();
  report(`${name}-500-scroll`, scroll);
  if (strict) {
    expect(
      runs.medianLongestMs,
      "longest task while rendering 500 rows (median run)",
    ).toBeLessThanOrEqual(LONGEST_TASK_MS);
  }
}

export const TAB_CYCLES = 30;

export const NODE_GROWTH_BUDGET = 600;

export async function startPeakHeap(
  page: Page,
): Promise<() => Promise<number>> {
  const cdp = await page.context().newCDPSession(page);
  let peak = 0;
  let running = true;
  const loop = (async () => {
    while (running) {
      const { usedSize } = await cdp.send("Runtime.getHeapUsage");
      peak = Math.max(peak, usedSize);
      await new Promise((r) => setTimeout(r, 100));
    }
  })();
  return async () => {
    running = false;
    await loop;
    await cdp.detach();
    return Math.round((peak / 1024 / 1024) * 10) / 10;
  };
}

// "Load all" streams a whole view past the 1000-row page cap. Orders searched
// for "paid" is 50,000 rows; customers named "Customer 1…" is 11,112.
