import type { Page } from "@playwright/test";
import { startPerf, type PerfReport } from "../perf";
import { measureMemory } from "../heap";
import { snap } from "../snap";
import { expandTree, expect, main, openTreeItem, test } from "../smoke";

// Tracing snapshots the DOM in the page's main thread on every action, which
// a long grid turns into a long task of its own; measured runs go untraced.
test.use({ trace: "off" });

// Budget from the UX audit: rendering a 500-row result raises no long task.
// It is checked on the median run, so one burst of host contention does
// not fail it; the worst run is reported next to it.
const LONGEST_TASK_MS = 50;
const RUNS = 10;
const strict = process.env.LIVE_PERF_STRICT !== "0";

function report(name: string, value: unknown): void {
  test
    .info()
    .annotations.push({ type: name, description: JSON.stringify(value) });
  console.log(`[perf] ${name}: ${JSON.stringify(value)}`);
}

// Scrolls the tallest scrollable element under main, a step per frame pair,
// so the same measure works whatever renders the grid.
async function scrollResults(page: Page): Promise<void> {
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

function editor(page: Page) {
  return main(page).getByRole("textbox", { name: "SQL editor" });
}

async function runQuery(page: Page, sql: string): Promise<void> {
  await editor(page).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(sql);
  await page.keyboard.press("Escape");
}

async function measureRuns(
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

async function sqlConsole(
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

test("result grid perf: mongo documents open and scroll", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(300_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("mongodb");
  await expandTree(page, ["Databases", "shop"]);
  const stop = await startPerf(page);
  const t0 = Date.now();
  await openTreeItem(page, "customers");
  await expect(
    main(page).getByText("customer1@example.test").first(),
  ).toBeVisible({ timeout: 30_000 });
  report("mongo-open-ms", Date.now() - t0);
  await page.waitForTimeout(300);
  const open = await stop();
  report("mongo-open", open);
  const nodes = await page.evaluate(
    () => document.querySelectorAll("main *").length,
  );
  report("mongo-dom-nodes", nodes);
  const stopScroll = await startPerf(page);
  await scrollResults(page);
  // Report only: the collection panel still mounts in one task.
  report("mongo-scroll", await stopScroll());
});

// Switching a collection's tabs back and forth must not keep what each visit
// mounted: after GC the page holds about the same nodes and listeners.
const TAB_CYCLES = 30;
const NODE_GROWTH_BUDGET = 600;

test("result grid perf: mongo tab cycling releases what it mounted", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(300_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("mongodb");
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, "customers");
  const documents = main(page).getByRole("tab", { name: "Documents" });
  const indexes = main(page).getByRole("tab", { name: "Indexes" });
  const firstDoc = main(page).getByText("customer1@example.test").first();
  await expect(firstDoc).toBeVisible({ timeout: 30_000 });
  // One warm-up visit so both tabs have mounted once before the baseline.
  await indexes.click();
  await expect(main(page).getByText("_id_").first()).toBeVisible();
  await documents.click();
  await expect(firstDoc).toBeVisible();
  const before = await measureMemory(page);
  for (let i = 0; i < TAB_CYCLES; i++) {
    await indexes.click();
    await expect(main(page).getByText("_id_").first()).toBeVisible();
    await documents.click();
    await expect(firstDoc).toBeVisible();
  }
  const after = await measureMemory(page);
  const growth = {
    nodes: after.nodes - before.nodes,
    listeners: after.listeners - before.listeners,
    detachedNodes: after.detachedNodes - before.detachedNodes,
    heapMB: Math.round((after.heapMB - before.heapMB) * 10) / 10,
  };
  report("mongo-tab-cycles", { before, after, growth });
  if (strict) expect(growth.nodes).toBeLessThan(NODE_GROWTH_BUDGET);
});

// Paging a 1000-row table replaces the whole window of rows; it is reported
// against the same long-task budget.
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
async function startPeakHeap(page: Page): Promise<() => Promise<number>> {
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
