import { docker, targetContainer } from "../docker";
import { seedLogTargets } from "./logTargets";
import { expect, main, test } from "../smoke";
import { setTheme } from "../snap";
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
  test.beforeAll(() => {
    // Seeding pulls an image on a fresh slot.
    test.setTimeout(180_000);
    seedLogTargets();
  });

  test("stats show unit-formatted rates, thresholds and a time range", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Stats");
    const panel = main(page);
    await expect(panel.getByText("History")).toBeVisible({ timeout: 30_000 });
    await page.waitForTimeout(6000);
    await expect(
      panel.locator("[data-test=metrics-chart] canvas").first(),
    ).toBeVisible();
    const summary = await panel
      .locator('[data-test=metrics-chart] [role=img][aria-label^="Network"]')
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

    await setTheme(page, "dark");
    await page.waitForTimeout(800);
    await shot(page, "metrics-container-stats-dark");
    await setTheme(page, "light");
  });
});
