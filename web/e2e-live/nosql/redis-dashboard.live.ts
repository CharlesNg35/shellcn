import { expect, main, test } from "../smoke";
import { shot } from "../observability";

test.describe("redis dashboard", () => {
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

    const mountedCells = main(page).locator(
      '[data-test="dashboard-cell"][data-mounted]',
    );
    for (let i = 0; i < (await mountedCells.count()); i++) {
      const cell = mountedCells.nth(i);
      const controls =
        (await cell.locator('[data-test="dashboard-cell-reload"]').count()) +
        (await cell.getByRole("button", { name: "Refresh" }).count());
      expect(controls, `refresh controls in cell ${i}`).toBeLessThanOrEqual(1);
    }
    await main(page)
      .locator('[data-test="dashboard-cell-reload"]')
      .or(main(page).getByRole("button", { name: "Refresh" }))
      .first()
      .click();
    await expect(cells.first()).toBeVisible();
    await page.setViewportSize({ width: 760, height: 900 });
    await shot(page, "dashboard-overview-narrow");
    await page.setViewportSize({ width: 1440, height: 900 });
  });
});
