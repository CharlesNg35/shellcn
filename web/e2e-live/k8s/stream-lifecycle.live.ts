import type { APIRequestContext, Page, Response } from "@playwright/test";
import { closeAllWorkbenchTabs, serverStats } from "../lifecycle-helpers";
import { logViewport } from "../observability";
import { expandTree, expect, grid, main, openTreeItem, test } from "../smoke";

const CYCLES = 30;
// The client keeps a released stream for a 2 s grace before closing it.
const RELEASE_GRACE_MS = 2_000;

async function settledStats(request: APIRequestContext) {
  let last = await serverStats(request);
  await expect
    .poll(
      async () => {
        const next = await serverStats(request);
        const steady =
          next.ws === last.ws &&
          Math.abs(next.goroutines - last.goroutines) <= 1;
        last = next;
        return steady;
      },
      { timeout: 20_000, intervals: [1_000] },
    )
    .toBe(true);
  return last;
}

async function openTab(page: Page, name: string): Promise<void> {
  await main(page).getByRole("tab", { name, exact: true }).click();
}

async function catalogHasAgents(request: APIRequestContext): Promise<boolean> {
  const res = await request.get("/api/connections");
  const list = (await res.json()) as { transport: string }[];
  return list.some((c) => c.transport === "agent");
}

test("cycling a deployment's detail tabs leaves no stream behind, and an idle Logs tab only revalidates the catalog", async ({
  page,
  request,
  connectLive,
}) => {
  test.setTimeout(300_000);
  await connectLive("kubernetes");
  await page.waitForLoadState("networkidle").catch(() => {});
  const beforeDetail = await settledStats(request);

  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Deployments");
  const row = grid(page)
    .getByRole("row")
    .filter({ hasText: "live-logger" })
    .first();
  await expect(row).toBeVisible({ timeout: 30_000 });
  await row.click();
  const tabs = main(page).getByRole("tab");
  await expect(tabs.first()).toBeVisible({ timeout: 30_000 });
  const tabNames = (await tabs.allInnerTexts()).map((t) => t.trim());
  expect(tabNames).toContain("Logs");
  const cycle = [...tabNames.filter((n) => n !== "Logs"), "Logs"];

  for (const name of cycle) {
    await openTab(page, name);
    await page.waitForTimeout(1_000);
  }
  await expect(
    logViewport(page).locator('[data-test="log-line"]').first(),
  ).toBeVisible({ timeout: 60_000 });
  await page.waitForTimeout(RELEASE_GRACE_MS + 1_000);
  const onLogs = await settledStats(request);

  for (let i = 0; i < CYCLES; i++) {
    for (const name of cycle) {
      await openTab(page, name);
      await page.waitForTimeout(120);
    }
  }
  await page.waitForTimeout(RELEASE_GRACE_MS + 1_000);
  // Sampled on the same tab as the baseline: a watch tab left active would
  // otherwise read as one extra socket.
  const afterCycles = await settledStats(request);
  expect(afterCycles.ws).toBe(onLogs.ws);
  expect(afterCycles.goroutines).toBeLessThanOrEqual(onLogs.goroutines + 2);

  // An idle workspace only revalidates the catalog: each check is an empty 304
  // unless something changed. Full reads happen only for agent presence.
  const agents = await catalogHasAgents(page.request);
  const catalogReads: number[] = [];
  const sessionCalls: string[] = [];
  const onResponse = (res: Response) => {
    const path = new URL(res.url()).pathname;
    if (path === "/api/connections" || path === "/api/connection-folders")
      catalogReads.push(res.status());
    if (/\/api\/connections\/[^/]+\/session$/.test(path))
      sessionCalls.push(res.request().method());
  };
  page.on("response", onResponse);
  await page.waitForTimeout(31_000);
  page.off("response", onResponse);
  if (!agents) expect(catalogReads.filter((s) => s !== 304)).toEqual([]);
  expect(sessionCalls.length).toBeLessThanOrEqual(1);

  expect(await closeAllWorkbenchTabs(page)).toBeGreaterThan(0);
  await expect
    .poll(async () => (await serverStats(request)).ws, { timeout: 20_000 })
    .toBeLessThanOrEqual(beforeDetail.ws);
  await expect
    .poll(async () => (await serverStats(request)).goroutines, {
      timeout: 30_000,
    })
    .toBeLessThanOrEqual(beforeDetail.goroutines + 2);
});
