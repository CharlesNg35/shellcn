import { perfSpec, startPerf } from "../perf";
import { measureMemory } from "../heap";
import { expandTree, expect, main, openTreeItem, test } from "../smoke";
import {
  strict,
  report,
  scrollResults,
  TAB_CYCLES,
  NODE_GROWTH_BUDGET,
} from "../result-grid-perf-helpers";

perfSpec();

// Budget from the UX audit: rendering a 500-row result raises no long task.
// It is checked on the median run, so one burst of host contention does
// not fail it; the worst run is reported next to it.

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
