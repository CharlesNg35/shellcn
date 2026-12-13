import type { Page } from "@playwright/test";
import { snap, snapOverlay } from "../snap";
import { docker, targetContainer } from "../docker";
import { expect, grid, main, openTreeItem, test } from "../smoke";
import { seedComposeProject, seedLogTargets } from "../containers/logTargets";
import { logViewport, openContainerTab } from "../observability";

const WIDTHS = [1024, 1440, 1920];

function charts(page: Page) {
  return main(page).locator("[data-test=metrics-chart]:visible");
}

async function snapWidths(page: Page, name: string): Promise<void> {
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 900 });
    await page.waitForTimeout(400);
    await snap(page, `${name}-${width}`);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
}

test.describe("observability experience", () => {
  test.beforeAll(() => {
    test.setTimeout(180_000);
    seedLogTargets();
    seedComposeProject();
  });

  test("server monitor charts open with history, sync the crosshair and toggle series", async ({
    page,
    connectLive,
  }) => {
    test.setTimeout(300_000);
    await connectLive("server_monitor");
    await expect(charts(page).first()).toBeVisible({ timeout: 30_000 });
    // The agent records the host every few seconds from its start, so the
    // first chart already holds more than the live samples.
    await expect
      .poll(async () =>
        Number(await charts(page).first().getAttribute("data-points")),
      )
      .toBeGreaterThan(1);
    await snapWidths(page, "agent-overview");

    const first = charts(page).first();
    const box = (await first.locator("canvas").boundingBox())!;
    await page.mouse.move(box.x + box.width * 0.6, box.y + box.height / 2);
    await expect(first.locator("figcaption")).not.toContainText("Latest");
    await expect(charts(page).nth(1).locator("figcaption")).not.toContainText(
      "Latest",
    );
    await snap(page, "agent-overview-hover");

    const memory = first
      .locator("[data-test=metrics-legend-item]")
      .filter({ hasText: "Memory" });
    await memory.click();
    await expect(memory).toHaveAttribute("aria-pressed", "false");
    await memory.click();
    await expect(memory).toHaveAttribute("aria-pressed", "true");

    // Visiting every tab and coming back keeps the history and keeps adding
    // to it.
    const points = async () =>
      Number(await charts(page).first().getAttribute("data-points"));
    const before = await points();
    const tabs = main(page).getByRole("tablist").first().getByRole("tab");
    const count = await tabs.count();
    for (let i = 1; i < count; i++) await tabs.nth(i).click();
    await tabs.first().click();
    expect(await points()).toBeGreaterThanOrEqual(before);
    await expect.poll(points, { timeout: 30_000 }).toBeGreaterThan(before);
  });

  test("container stats and logs look right at every width", async ({
    page,
    connectLive,
  }) => {
    test.setTimeout(300_000);
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Stats");
    await expect(charts(page).first()).toBeVisible({ timeout: 30_000 });
    await page.waitForTimeout(5000);
    await snapWidths(page, "docker-stats");

    await main(page).getByRole("tab", { name: "Logs", exact: true }).click();
    await expect(
      logViewport(page).locator('[data-test="log-text"]').first(),
    ).toBeVisible({ timeout: 30_000 });
    await snapWidths(page, "docker-logs");

    await main(page).locator('[data-test="log-filter"]').fill("slow query");
    await main(page).locator('[data-test="log-follow"]').click();
    await logViewport(page)
      .locator('[data-test="log-json-open"]')
      .first()
      .click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.locator('[data-test="log-json"]')).toContainText(
      '"msg": "slow query"',
    );
    await snapOverlay(page, "docker-logs-json");
    await page.keyboard.press("Escape");
    await main(page).locator('[data-test="log-filter"]').fill("");
    await main(page).locator('[data-test="log-follow"]').click();

    // Leaving and reopening the stats tab brings its history back at once.
    await main(page).getByRole("tab", { name: "Stats", exact: true }).click();
    await expect
      .poll(async () =>
        Number(await charts(page).first().getAttribute("data-points")),
      )
      .toBeGreaterThan(5);
  });

  test("compose project logs merge every service with a source filter", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openTreeItem(page, "Compose");
    const row = grid(page)
      .getByRole("row")
      .filter({ hasText: "live-shop" })
      .first();
    await expect(row).toBeVisible({ timeout: 20_000 });
    await row.click();
    await main(page).getByRole("tab", { name: "Logs", exact: true }).click();
    const text = logViewport(page).locator('[data-test="log-text"]');
    await expect(text.filter({ hasText: "web handled" }).first()).toBeVisible({
      timeout: 30_000,
    });
    await expect(
      text.filter({ hasText: "worker handled" }).first(),
    ).toBeVisible({
      timeout: 30_000,
    });
    await expect(main(page).locator('[data-test="log-sources"]')).toBeVisible();
    // The backlog is merged by time, so both services interleave on screen
    // rather than one service's tail following the other's.
    const shown = await text.allTextContents();
    const worker = shown.filter((t) => t.includes("worker handled")).length;
    const web = shown.filter((t) => t.includes("web handled")).length;
    expect(Math.min(worker, web)).toBeGreaterThan(shown.length / 4);
    await snap(page, "compose-logs");

    // A service that restarts mid-follow is picked up again, with a notice.
    docker(
      "exec",
      targetContainer("docker"),
      "docker",
      "restart",
      "-t",
      "1",
      "live-shop-worker-1",
    );
    await expect(
      logViewport(page).getByText(/worker restarted, reattached at/),
    ).toBeVisible({ timeout: 30_000 });
    // The restarted worker counts from 1 again, and its lines keep coming.
    await expect
      .poll(
        async () => {
          const lines = await text
            .filter({ hasText: "worker handled job" })
            .allTextContents();
          const last = lines.at(-1)?.match(/job (\d+)$/);
          return last ? Number(last[1]) : Infinity;
        },
        { timeout: 30_000 },
      )
      .toBeLessThan(100);
    await snap(page, "compose-logs-after-restart");
  });
});
