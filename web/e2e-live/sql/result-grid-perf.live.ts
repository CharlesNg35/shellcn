import { perfSpec, startPerf, type PerfReport } from "../perf";
import { measureMemory } from "../heap";
import { snap } from "../snap";
import { expandTree, expect, main, openTreeItem, test } from "../smoke";
import {
  LONGEST_TASK_MS,
  strict,
  report,
  scrollResults,
  sqlConsole,
  startPeakHeap,
} from "../result-grid-perf-helpers";

perfSpec();

// Budget from the UX audit: rendering a 500-row result raises no long task.
// It is checked on the median run, so one burst of host contention does
// not fail it; the worst run is reported next to it.

test("result grid perf: postgresql 500-row result", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(300_000);
  await sqlConsole(page, connectLive, "postgresql");
});

test("result grid perf: mysql 500-row result", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(300_000);
  await sqlConsole(page, connectLive, "mysql");
});

test("table perf: 1000-row page changes", async ({ page, connectLive }) => {
  test.setTimeout(300_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("postgresql");
  await page.evaluate(() =>
    localStorage.setItem(
      "shellcn.preferences",
      JSON.stringify({ defaultPageSize: 1000 }),
    ),
  );
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "customers");
  const firstRow = page.locator("main tbody tr[data-rid]").first();
  await expect(firstRow).toBeVisible({ timeout: 30_000 });
  // CSS locators only: a role query (main(page) included) walks the 1000-row
  // DOM in the page's main thread and would be measured as the app's own
  // long task.
  const next = page.locator('main button[aria-label="Next Page"]');
  const reports: PerfReport[] = [];
  for (let i = 0; i < 5; i++) {
    const before = await firstRow.innerText();
    const stop = await startPerf(page);
    await next.click();
    await expect(firstRow).not.toHaveText(before, { timeout: 30_000 });
    await page.waitForTimeout(300);
    reports.push(await stop());
  }
  const longest = reports.map((r) => r.longestMs).sort((a, b) => a - b);
  const median = longest[Math.floor(longest.length / 2)]!;
  report("table-1000-page-changes", {
    medianLongestMs: median,
    worstLongestMs: longest.at(-1),
  });
  if (strict) expect(median).toBeLessThan(LONGEST_TASK_MS);
});

// Peak JS heap while a load streams in, read over CDP every 100 ms without
// forcing a GC, so a transient spike shows next to the settled post-GC heap.

for (const { table, term, rows } of [
  { table: "customers", term: "Customer 1", rows: 11_112 },
  { table: "orders", term: "paid", rows: 50_000 },
]) {
  test(`table perf: load all ${rows.toLocaleString("en-US")} rows`, async ({
    page,
    connectLive,
  }) => {
    test.setTimeout(300_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    await connectLive("postgresql");
    await expandTree(page, ["Databases", "shop", "public"]);
    await openTreeItem(page, table);
    const firstRow = main(page).locator("tbody tr[data-rid]").first();
    await expect(firstRow).toBeVisible({ timeout: 30_000 });
    const searched = page.waitForResponse((r) =>
      r.url().includes(encodeURIComponent(term).split("%20")[0]),
    );
    await main(page).getByPlaceholder("Filter…").fill(term);
    await searched;
    await expect(
      main(page).locator('[data-test="table-load-all-start"]'),
    ).toBeVisible();
    const before = await measureMemory(page);
    const peak = await startPeakHeap(page);
    const stop = await startPerf(page);
    const t0 = Date.now();
    await main(page).locator('[data-test="table-load-all-start"]').click();
    const status = main(page).locator('[data-test="table-load-all-status"]');
    await expect(status).toHaveText(
      `All ${rows.toLocaleString("en-US")} rows`,
      { timeout: 240_000 },
    );
    const loadMs = Date.now() - t0;
    const load = await stop();
    const peakMB = await peak();
    const scrollStop = await startPerf(page);
    await scrollResults(page);
    const scroll = await scrollStop();
    const after = await measureMemory(page);
    report(`load-all-${rows}`, {
      loadMs,
      longTasks: load.longTasks,
      longestMs: load.longestMs,
      blockingMs: load.blockingMs,
      heapBeforeMB: before.heapMB,
      heapPeakMB: peakMB,
      heapAfterMB: after.heapMB,
      nodes: after.nodes,
      scrollFps: scroll.fpsAvg,
      scrollLongestMs: scroll.longestMs,
    });
    expect(await main(page).locator("tbody tr[data-rid]").count()).toBeLessThan(
      200,
    );
    await snap(page, `load-all-${rows}`);
    if (strict) expect(load.longestMs).toBeLessThan(LONGEST_TASK_MS * 2);
  });
}
