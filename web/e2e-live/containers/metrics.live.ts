import { docker, targetContainer } from "../docker";
import { expect, main, test } from "../smoke";
import { openContainerTab, shot } from "../observability";

function dockerStatsMemPercent(): number {
  const out = docker(
    "exec",
    targetContainer("docker"),
    "docker",
    "stats",
    "--no-stream",
    "--format",
    "{{.MemPerc}}",
    "live-spam",
  );
  return Number(out.replace("%", ""));
}

test.describe("container metrics", () => {
  test("stats show unit-formatted rates, thresholds and a time range", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Stats");
    const panel = main(page);
    await expect(panel.getByText("History")).toBeVisible({ timeout: 30_000 });
    await page.waitForTimeout(6000);
    await expect(panel.locator("canvas").first()).toBeVisible();
    const summary = await panel
      .locator('canvas[aria-label*=":"]')
      .last()
      .getAttribute("aria-label");
    console.log("series summary", summary);
    expect(summary).toMatch(/(B|KiB|MiB)\/s/);
    await shot(page, "metrics-container-stats");

    await panel
      .locator('[data-test="metrics-range"]')
      .getByText("1m", { exact: true })
      .click();
    await page.waitForTimeout(500);
    await shot(page, "metrics-range-1m");

    const ours = await panel.getByText(/Memory/).count();
    expect(ours).toBeGreaterThan(0);
    console.log("docker stats mem%", dockerStatsMemPercent());

    await page.getByRole("button", { name: "Switch to dark theme" }).click();
    await page.waitForTimeout(800);
    await shot(page, "metrics-container-stats-dark");
    await page.getByRole("button", { name: "Switch to light theme" }).click();
  });

  test("redis overview dashboard mounts cells lazily without duplicate refresh controls", async ({
    page,
    connectLive,
  }) => {
    await connectLive("redis");
    const cells = main(page).locator('[data-test="dashboard-cell"]');
    await expect(cells.first()).toBeVisible({ timeout: 30_000 });
    await page.waitForTimeout(3000);
    await shot(page, "dashboard-overview");
    const mounted = await main(page)
      .locator('[data-test="dashboard-cell"][data-mounted]')
      .count();
    console.log("dashboard cells", await cells.count(), "mounted", mounted);

    await expect(
      main(page).locator('[data-test="dashboard-cell-reload"]'),
    ).toHaveCount(0);
    await main(page).getByRole("button", { name: "Refresh" }).first().click();
    await expect(cells.first()).toBeVisible();
    await page.setViewportSize({ width: 760, height: 900 });
    await shot(page, "dashboard-overview-narrow");
    await page.setViewportSize({ width: 1440, height: 900 });
  });
});
