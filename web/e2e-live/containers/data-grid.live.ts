import { expect, expectRow, grid, openTreeItem, test } from "../smoke";
import { snapOverlay } from "../snap";

test("data grid: docker containers have per-row lifecycle actions", async ({
  page,
  connectLive,
}) => {
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-stopped");
  const row = grid(page)
    .locator("tbody tr")
    .filter({ hasText: "live-stopped" });
  await row.locator("td[data-col]").first().click({ button: "right" });
  const menu = page.locator('[data-test="grid-context-menu"]');
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Lifecycle" }).hover();
  await expect(menu.getByRole("menuitem", { name: /^Start/ })).toBeVisible();
  await snapOverlay(page, "container-context-menu");
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();

  await row.locator('[data-test="row-menu-button"]').click();
  const rowMenu = page.locator('[data-test="grid-row-menu"]');
  await rowMenu.getByRole("menuitem", { name: "Lifecycle" }).click();
  await expect(rowMenu.getByRole("menuitem", { name: /^Start/ })).toBeVisible();
  await page.keyboard.press("Escape");

  // Destructive actions trail every group in the menu.
  await row.locator("td[data-col]").first().click({ button: "right" });
  const labels = await menu.getByRole("menuitem").allInnerTexts();
  const lifecycle = labels.findIndex((l) => l.includes("Lifecycle"));
  const remove = labels.findIndex((l) => /^\s*Remove/.test(l));
  expect(lifecycle).toBeGreaterThanOrEqual(0);
  expect(remove).toBeGreaterThan(lifecycle);
  await page.keyboard.press("Escape");

  // The row menu runs an input action through the same form as the toolbar.
  const running = grid(page)
    .locator("tbody tr")
    .filter({ hasText: "live-idle" });
  await running.locator('[data-test="row-menu-button"]').click();
  await rowMenu.getByRole("menuitem", { name: "Open port" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText("Published port")).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();

  const status = row.locator('td[data-col="status"] [data-pc-name="tag"]');
  if (await status.count()) {
    const clipped = await status.evaluate(
      (el) =>
        el.scrollWidth > el.clientWidth ||
        el.getBoundingClientRect().right >
          el.closest("td")!.getBoundingClientRect().right,
    );
    expect(clipped).toBe(false);
  }
});
