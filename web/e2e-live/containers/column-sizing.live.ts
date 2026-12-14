import { snapCurrent } from "../snap";
import { expect, expectRow, main, openTreeItem, test } from "../smoke";
import { sweep } from "../column-sizing-helpers";

test("column sizing: docker containers", async ({ page, connectLive }) => {
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-idle");
  await sweep(page, "docker-containers");
  // Short of room the secondary controls fold to icons, then into one menu;
  // the toolbar stays one row and Columns stays reachable either way.
  const toolbar = main(page).locator('[data-test="table-toolbar"]');
  const more = main(page).locator('[data-test="table-more"]');
  const chooser = main(page).locator('[data-test="column-chooser"]');
  for (const width of [860, 700]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(main(page).getByPlaceholder("Filter…")).toBeVisible();
    await expect
      .poll(async () => (await toolbar.boundingBox())?.height ?? 0)
      .toBeLessThan(56);
    if (await more.isVisible()) {
      await more.click();
      const menu = page.locator('[data-test="table-more-menu"]');
      await expect(
        menu.getByRole("menuitem", { name: "Refresh" }),
      ).toBeVisible();
      await menu.getByRole("menuitem", { name: "Columns…" }).click();
    } else {
      await chooser.click();
    }
    await expect(page.getByRole("listbox").first()).toBeVisible();
    await snapCurrent(page, `docker-containers-${width}-columns`);
    await page.keyboard.press("Escape");
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(more).toBeHidden();
  await expect(chooser).toBeVisible();
});
