import type { Page } from "@playwright/test";
import { measureDom, measureHeap, megabytes } from "../heap";
import { serverStats, trackWebSockets } from "../lifecycle-helpers";
import { perfSpec, startPerf } from "../perf";
import { probeServer } from "../server";
import { snap } from "../snap";
import { expect, main, test } from "../smoke";
import { seedLogTargets } from "../containers/logTargets";
import { logViewport, openContainerTab } from "../observability";

perfSpec();

interface Sample {
  label: string;
  heapMB: number;
  nodes: number;
  listeners: number;
  rssMB: number;
  goroutines: number;
  ws: number;
}

async function sample(page: Page, label: string): Promise<Sample> {
  const [heap, dom, server] = await Promise.all([
    measureHeap(page),
    measureDom(page),
    probeServer(),
  ]);
  const stats = await serverStats(page.request);
  const s = {
    label,
    heapMB: megabytes(heap.usedBytes),
    nodes: dom.nodes,
    listeners: dom.listeners,
    rssMB: megabytes(server.rssBytes),
    goroutines: stats.goroutines,
    ws: stats.ws,
  };
  console.log(`[obs-perf] ${JSON.stringify(s)}`);
  return s;
}

const CHART =
  "[data-test=metrics-chart], section[aria-label='Metric history'] canvas";

function workspaceTabs(page: Page) {
  return main(page).getByRole("tablist").first().getByRole("tab");
}

// Points the first metrics chart holds, read from its accessible summary.
async function chartPoints(page: Page): Promise<number> {
  const label = await main(page)
    .locator(CHART)
    .first()
    .getAttribute("data-points")
    .catch(() => null);
  return Number(label ?? 0);
}

test.describe("observability performance", () => {
  test.beforeAll(() => {
    test.setTimeout(180_000);
    seedLogTargets();
  });

  test("server monitor tabs stay light after many visits", async ({
    page,
    connectLive,
  }) => {
    test.setTimeout(600_000);
    await connectLive("server_monitor");
    const t0 = Date.now();
    await expect(main(page).getByText("CPU & Memory").first()).toBeVisible({
      timeout: 30_000,
    });
    await expect(main(page).locator(CHART).first()).toBeVisible({
      timeout: 30_000,
    });
    console.log(`[obs-perf] agent first chart ${Date.now() - t0} ms`);
    console.log(`[obs-perf] agent points on open ${await chartPoints(page)}`);
    await snap(page, "agent-overview");

    const tabs = workspaceTabs(page);
    const count = await tabs.count();
    for (let i = 0; i < count; i++) {
      await tabs.nth(i).click();
      await page.waitForTimeout(600);
    }
    await tabs.first().click();
    await page.waitForTimeout(1000);
    const base = await sample(page, "agent after one visit of every tab");
    for (let cycle = 0; cycle < 30; cycle++) {
      for (let i = 0; i < count; i++) {
        await tabs.nth(i).click();
        await page.waitForTimeout(150);
      }
    }
    await tabs.first().click();
    await page.waitForTimeout(2000);
    const after = await sample(page, "agent after 30 cycles");
    console.log(
      `[obs-perf] agent delta nodes ${after.nodes - base.nodes} listeners ${after.listeners - base.listeners} heap ${(after.heapMB - base.heapMB).toFixed(1)} MB`,
    );

    // Reopening the overview after leaving it must show the history again.
    await tabs.nth(1).click();
    await page.waitForTimeout(500);
    await tabs.first().click();
    await expect(main(page).locator(CHART).first()).toBeVisible();
    await page.waitForTimeout(300);
    console.log(`[obs-perf] agent points on reopen ${await chartPoints(page)}`);
  });

  test("docker logs and stats stream smoothly and release on close", async ({
    page,
    connectLive,
  }) => {
    test.setTimeout(600_000);
    const sockets = trackWebSockets(page);
    await connectLive("docker");
    const t0 = Date.now();
    await openContainerTab(page, "live-spam", "Logs");
    await expect(
      logViewport(page).locator('[data-test="log-text"]').first(),
    ).toBeVisible({ timeout: 30_000 });
    console.log(`[obs-perf] logs first line ${Date.now() - t0} ms`);
    const stop = await startPerf(page);
    await page.waitForTimeout(10_000);
    const logsPerf = await stop();
    console.log(`[obs-perf] logs streaming ${JSON.stringify(logsPerf)}`);

    const t1 = Date.now();
    await main(page).getByRole("tab", { name: "Stats", exact: true }).click();
    await expect(main(page).locator(CHART).first()).toBeVisible({
      timeout: 30_000,
    });
    console.log(`[obs-perf] stats first chart ${Date.now() - t1} ms`);
    const stopStats = await startPerf(page);
    await page.waitForTimeout(10_000);
    console.log(
      `[obs-perf] stats streaming ${JSON.stringify(await stopStats())}`,
    );
    await snap(page, "docker-stats");

    const base = await sample(page, "docker before open/close");
    for (let i = 0; i < 30; i++) {
      await main(page).getByRole("tab", { name: "Logs", exact: true }).click();
      await page.waitForTimeout(250);
      await main(page).getByRole("tab", { name: "Stats", exact: true }).click();
      await page.waitForTimeout(250);
    }
    const after = await sample(page, "docker after 30 logs/stats switches");
    console.log(
      `[obs-perf] docker delta nodes ${after.nodes - base.nodes} listeners ${after.listeners - base.listeners} ws ${sockets.live()}`,
    );
  });

  test("ten-minute soak of docker logs and stats", async ({
    page,
    connectLive,
  }) => {
    test.skip(!process.env.LIVE_SOAK, "set LIVE_SOAK=1 to run the soak");
    test.setTimeout(900_000);
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Logs");
    await expect(
      logViewport(page).locator('[data-test="log-text"]').first(),
    ).toBeVisible({ timeout: 30_000 });
    await main(page).getByRole("tab", { name: "Stats", exact: true }).click();
    await page.waitForTimeout(1000);
    await main(page).getByRole("tab", { name: "Logs", exact: true }).click();
    for (let minute = 0; minute <= 10; minute++) {
      await sample(page, `soak minute ${minute}`);
      if (minute < 10) await page.waitForTimeout(60_000);
    }
  });
});
